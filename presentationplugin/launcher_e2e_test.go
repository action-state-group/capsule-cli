package presentationplugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests run this repository's real binaries end to end: the core
// (cmd/capsulectl) forwards a page line (`--html`) to the real presentation
// plugin (cmd/capsulectl-presentation) installed on a plugin root. The core's
// own copy of these cases skips when the plugin source is absent, so the only
// run that holds the real pair together is this one (capsule-cli#870). The
// built binaries are subprocesses: the exported cli API has no helper that
// runs the launcher.

var (
	builtOnce sync.Once
	builtDir  string
	builtErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if builtDir != "" {
		os.RemoveAll(builtDir)
	}
	os.Exit(code)
}

// builtBinaries builds both binaries once per test run, under a name that
// plugin discovery does not take for a launcher (capsulectl-<name> is one).
func builtBinaries(t *testing.T) (core, plugin string) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds the core and the plugin")
	}
	builtOnce.Do(func() {
		builtDir, builtErr = os.MkdirTemp("", "presentation-e2e-")
		if builtErr != nil {
			return
		}
		for _, b := range []struct{ out, pkg string }{
			{"core", "../cmd/capsulectl"},
			{"plugin", "../cmd/capsulectl-presentation"},
		} {
			cmd := exec.Command("go", "build", "-o", filepath.Join(builtDir, b.out), b.pkg)
			cmd.Env = append(os.Environ(), "GOFLAGS=")
			if out, err := cmd.CombinedOutput(); err != nil {
				builtErr = fmt.Errorf("go build %s: %w\n%s", b.pkg, err, out)
				return
			}
		}
	})
	require.NoError(t, builtErr)
	return filepath.Join(builtDir, "core"), filepath.Join(builtDir, "plugin")
}

// e2eProfile is a sqlite profile (a jsonl one writes no page) in a throwaway
// configuration directory, driven through the built core.
type e2eProfile struct {
	t       *testing.T
	core    string
	plugins string
	dir     string
	env     []string
}

func newE2EProfile(t *testing.T) *e2eProfile {
	t.Helper()
	core, _ := builtBinaries(t)
	dir := t.TempDir()
	plugins := filepath.Join(dir, "plugins")
	require.NoError(t, os.Mkdir(plugins, 0o755))
	require.NoError(t, os.Chmod(plugins, 0o755))
	p := &e2eProfile{t: t, core: core, plugins: plugins, dir: dir}
	p.env = append(os.Environ(),
		"XDG_CONFIG_HOME="+filepath.Join(dir, "config"),
		"CAPSULECTL_PLUGIN_ROOTS="+plugins,
		"CAPSULECTL_PLUGIN_API=",
		"CAPSULECTL_PAGE_LINE=",
	)
	seed := filepath.Join(dir, "seed")
	var key map[string]any
	require.NoError(t, json.Unmarshal([]byte(p.mustRun("key", "generate", "--output", seed)), &key))
	public := key["public_key"].(string)
	p.mustRun("profile", "create", "--name", "rep", "--type", "sqlite", "--sqlite-path", filepath.Join(dir, "store.db"),
		"--operator", "Example Operator", "--signing-key-file", seed, "--trusted-key", public,
		"--log-id", "rep-log", "--checkpoint-signing-key-file", seed, "--checkpoint-trusted-key", public)
	p.mustRun("store", "init", "--profile", "rep")
	return p
}

// run returns the exit code, stdout and stderr of one core invocation.
func (p *e2eProfile) run(args ...string) (int, string, string) {
	p.t.Helper()
	cmd := exec.Command(p.core, args...)
	cmd.Env = p.env
	cmd.Dir = p.dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, stdout.String(), stderr.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), stdout.String(), stderr.String()
	}
	require.NoError(p.t, err)
	return -1, "", ""
}

func (p *e2eProfile) mustRun(args ...string) string {
	p.t.Helper()
	code, stdout, stderr := p.run(args...)
	require.Equal(p.t, 0, code, "capsulectl %s: %s%s", strings.Join(args, " "), stdout, stderr)
	return stdout
}

// installPlugin puts the real presentation plugin on the trusted plugin root.
func (p *e2eProfile) installPlugin() {
	p.t.Helper()
	_, plugin := builtBinaries(p.t)
	raw, err := os.ReadFile(plugin)
	require.NoError(p.t, err)
	require.NoError(p.t, os.WriteFile(filepath.Join(p.plugins, "capsulectl-presentation"), raw, 0o755))
}

// publish seals one record and returns its capsule id.
func (p *e2eProfile) publish(action, request string) string {
	p.t.Helper()
	path := filepath.Join(p.dir, action+"-request.json")
	require.NoError(p.t, os.WriteFile(path, []byte(request), 0o600))
	var out map[string]any
	require.NoError(p.t, json.Unmarshal([]byte(p.mustRun("publish", "--profile", "rep", "--request", path)), &out))
	return out["capsule_id"].(string)
}

func sealRequest(action, payload string) string {
	return fmt.Sprintf(`{"spec_version":"capsule-seal-request/v1","capsule":{"ActionID":%q,"ActionType":"fyi","Operator":"example-operator","Developer":"example-developer","Timestamp":"2026-10-07T00:00:00Z"},"payload":%s}`, action, payload)
}

func (p *e2eProfile) checkpoint() { p.mustRun("cll", "checkpoint", "create", "--profile", "rep") }

// logEntries is the number of entries in the profile's log: a disclosure that
// goes on record adds one.
func (p *e2eProfile) logEntries() int {
	p.t.Helper()
	var out struct {
		Entries []json.RawMessage `json:"entries"`
	}
	require.NoError(p.t, json.Unmarshal([]byte(p.mustRun("cll", "list", "--profile", "rep", "--limit", "1000")), &out))
	return len(out.Entries)
}

// printedErrorObject is the error object a failed run prints on stdout.
func printedErrorObject(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var obj map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &obj), stdout)
	assert.Equal(t, "error", obj["voice"])
	return obj
}

const notInstalled = "this needs the capsulectl-presentation plugin, which is not installed"

// A report row citing a record the bundle does not carry: the page gate
// refuses its page (it would show 0 of 1 rows).
func (p *e2eProfile) unshowableReport() string {
	missing := strings.Repeat("0", 64)
	return p.publish("report", sealRequest("report", fmt.Sprintf(`{"spec_version":"report/v1","title":"T","rows":[{"row_id":"r","label":"L","status":"same","references":[{"type":"agent-action-capsule","digest_alg":"sha256","digest":%q,"citation_purpose":"acted_on"}]}]}`, missing)))
}

// bundle --html through the real plugin writes one self-contained page that
// holds the bundle the command printed, and the command the page names to
// re-check it offline accepts that file.
func TestRealPluginBundleHTMLWritesASelfCheckingPage(t *testing.T) {
	p := newE2EProfile(t)
	p.installPlugin()
	root := p.publish("check-config", sealRequest("check-config", `{"check":"config file","result":"same"}`))
	p.checkpoint()

	page := filepath.Join(p.dir, "bundle.html")
	code, stdout, stderr := p.run("bundle", "--profile", "rep", "--root", root, "--html", page)
	require.Equal(t, 0, code, stdout+stderr)
	raw, err := os.ReadFile(page)
	require.NoError(t, err)
	html := string(raw)
	assert.NotRegexp(t, `(?i)<(script|link|img|iframe)[^>]+(src|href)=`, html, "nothing is fetched")
	var printed map[string]any
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(stdout)), &printed))
	embedded, err := json.Marshal(embeddedBundleOf(t, html)["records"])
	require.NoError(t, err)
	printedRecords, err := json.Marshal(printed["records"])
	require.NoError(t, err)
	assert.JSONEq(t, string(printedRecords), string(embedded), "the page holds the bundle the command printed")
	hint := "capsulectl verify --bundle " + cli.ShellQuote(page)
	assert.Contains(t, html, `"verifierHint":`+strconv.Quote(hint), "the page names the command that re-checks this very file")
	p.mustRun("verify", "--bundle", page)

	// An existing file is never overwritten; a permalink takes no --html.
	code, _, stderr = p.run("bundle", "--profile", "rep", "--root", root, "--html", page)
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "already exists")
	permalinkPage := filepath.Join(p.dir, "x.html")
	code, stdout, stderr = p.run("permalink", "--profile", "rep", "--root", root, "--html", permalinkPage)
	assert.Equal(t, 2, code, stdout+stderr)
	assert.NoFileExists(t, permalinkPage)
}

// disclose --html with the plugin records the disclosure and writes the page;
// the same line without it refuses first: no page, no JSON, no disclosure on
// record, so installing the plugin and repeating records exactly one.
func TestRealPluginDiscloseHTMLNeedsThePluginAndThenRecordsOnce(t *testing.T) {
	p := newE2EProfile(t)
	root := p.publish("check-config", sealRequest("check-config", `{"check":"config file","result":"same"}`))
	p.checkpoint()
	dir := t.TempDir()
	page, out := filepath.Join(dir, "d.html"), filepath.Join(dir, "d.json")
	args := []string{"disclose", "--profile", "rep", "--root", root, "--html", page, "--out", out}
	entries := p.logEntries()

	code, stdout, stderr := p.run(args...)
	assert.Equal(t, 2, code, stdout)
	assert.Contains(t, stderr, notInstalled)
	assert.Contains(t, stderr, "capsulectl plugin install ./capsulectl-presentation", "the refusal names the fix")
	assert.NoFileExists(t, page)
	assert.NoFileExists(t, out)
	assert.Equal(t, entries, p.logEntries(), "no disclosure goes on record")

	p.installPlugin()
	code, stdout, stderr = p.run(args...)
	require.Equal(t, 0, code, stdout+stderr)
	assert.FileExists(t, page)
	assert.FileExists(t, out)
	assert.Equal(t, entries+1, p.logEntries(), "the disclosure is on record once")
}

// A page the gate refuses, through the real plugin: disclose --html exits 3
// before it writes a file or records anything.
func TestRealPluginDisclosePageGateRefusalWritesAndRecordsNothing(t *testing.T) {
	p := newE2EProfile(t)
	p.installPlugin()
	root := p.unshowableReport()
	p.checkpoint()
	dir := t.TempDir()
	page, out := filepath.Join(dir, "p.html"), filepath.Join(dir, "d.json")
	entries := p.logEntries()

	code, stdout, stderr := p.run("disclose", "--profile", "rep", "--root", root, "--html", page, "--out", out)
	assert.Equal(t, 3, code, stdout)
	assert.Contains(t, stderr, "would show 0 of 1 rows")
	assert.Equal(t, 1, strings.Count(stderr, "no page written"), "the refusal is printed once: %s", stderr)
	assert.NoFileExists(t, page)
	assert.NoFileExists(t, out)
	assert.Equal(t, entries, p.logEntries(), "no disclosure goes on record")
}

// bundle --html through the real plugin when the page gate refuses (the
// capsule's chain parent is a record the bundle cannot carry): the bundle
// JSON is still the one object on stdout, the refusal is printed once, exit
// 3, no page.
func TestRealPluginBundlePageGateRefusalStillPrintsTheBundle(t *testing.T) {
	p := newE2EProfile(t)
	p.installPlugin()
	missing := strings.Repeat("0", 64)
	root := p.publish("cites", fmt.Sprintf(`{"spec_version":"capsule-seal-request/v1","capsule":{"ActionID":"cites","ActionType":"fyi","Operator":"example-operator","Developer":"example-developer","Timestamp":"2026-10-07T00:00:00Z"},"chain":{"parent_capsule_id":%q,"relation":"follows"},"payload":{"x":1}}`, missing))
	p.checkpoint()
	page := filepath.Join(p.dir, "p.html")

	code, stdout, stderr := p.run("bundle", "--profile", "rep", "--root", root, "--html", page)
	assert.Equal(t, 3, code, stderr)
	assert.Equal(t, 1, strings.Count(stderr, "no page written"), stderr)
	assert.NoFileExists(t, page)
	var bundle map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &bundle), "one bundle object on stdout: %s", stdout)
	assert.Contains(t, bundle, "records")
}

// An output file that already exists is refused by name before anything is
// built or put on record, whichever flag names it, and its bytes stay as they
// were (capsule-cli#707).
func TestRealPluginExistingOutputIsRefusedByNameBeforeAnythingIsRecorded(t *testing.T) {
	p := newE2EProfile(t)
	p.installPlugin()
	root := p.publish("check-config", sealRequest("check-config", `{"check":"config file","result":"same"}`))
	p.checkpoint()
	for _, verb := range []string{"disclose", "bundle"} {
		for _, flag := range []string{"--out", "--html"} {
			t.Run(verb+flag, func(t *testing.T) {
				dir := t.TempDir()
				path, other := filepath.Join(dir, "existing"), filepath.Join(dir, "other")
				before := []byte("someone else's file\n")
				require.NoError(t, os.WriteFile(path, before, 0o600))
				args := []string{verb, "--profile", "rep", "--root", root, flag, path}
				if flag == "--html" {
					args = append(args, "--out", other)
				} else {
					args = append(args, "--html", other)
				}
				entries := p.logEntries()
				code, stdout, stderr := p.run(args...)
				assert.Equal(t, 2, code)
				want := flag + " " + path + " already exists; nothing was written or recorded; move it or pass another path"
				assert.Equal(t, "capsulectl: "+want+"\n", stderr)
				assert.Equal(t, want, printedErrorObject(t, stdout)["error"])
				after, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.Equal(t, before, after, "the existing file is not overwritten")
				assert.NoFileExists(t, other, "the other output is not written either")
				assert.Equal(t, entries, p.logEntries(), "no disclosure goes on record")
			})
		}
	}
}

// An output path that cannot be made is an operational error, not an
// existing output; a name with a newline or an escape is quoted, one line, in
// the message and the JSON alike.
func TestRealPluginOutputPathErrorsAreOperationalAndQuoted(t *testing.T) {
	p := newE2EProfile(t)
	p.installPlugin()
	root := p.publish("check-config", sealRequest("check-config", `{"check":"config file","result":"same"}`))
	p.checkpoint()
	dir := t.TempDir()

	dangling := filepath.Join(dir, "dangling")
	require.NoError(t, os.Symlink(filepath.Join(dir, "gone"), dangling))
	code, stdout, stderr := p.run("bundle", "--profile", "rep", "--root", root, "--out", filepath.Join(dangling, "b.json"))
	assert.Equal(t, 1, code, stdout)
	assert.NotContains(t, stderr, "already exists")
	assert.NotContains(t, stderr, "appeared while this command ran")

	odd := filepath.Join(dir, "a\nb\x1b[31m")
	require.NoError(t, os.WriteFile(odd, []byte("x"), 0o600))
	code, stdout, stderr = p.run("bundle", "--profile", "rep", "--root", root, "--out", odd)
	assert.Equal(t, 2, code)
	want := "--out " + strconv.Quote(odd) + " already exists; nothing was written or recorded; move it or pass another path"
	assert.Equal(t, "capsulectl: "+want+"\n", stderr)
	assert.Equal(t, want, printedErrorObject(t, stdout)["error"])
}

// The same file named by --html and --out, even through an alias: the page is
// written, then the JSON's own write says so and, for disclose, that the
// disclosure is already on record.
func TestRealPluginHTMLAndOutOnOneFileSaysWhatWasWritten(t *testing.T) {
	p := newE2EProfile(t)
	p.installPlugin()
	root := p.publish("check-config", sealRequest("check-config", `{"check":"config file","result":"same"}`))
	p.checkpoint()
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(".", link))

	same := filepath.Join(dir, "same")
	code, stdout, stderr := p.run("bundle", "--profile", "rep", "--root", root, "--html", same, "--out", filepath.Join(link, "same"))
	assert.Equal(t, 2, code)
	want := "--out " + filepath.Join(link, "same") + " is where --html just wrote the page; the bundle JSON was not written; pass another path for --out"
	assert.Equal(t, "capsulectl: "+want+"\n", stderr)
	assert.Equal(t, want, printedErrorObject(t, stdout)["error"])
	page, err := os.ReadFile(same)
	require.NoError(t, err)
	assert.Contains(t, string(page), "<html", "the page is what was written there")

	entries := p.logEntries()
	disclosed := filepath.Join(dir, "same-disclosed")
	code, _, stderr = p.run("disclose", "--profile", "rep", "--root", root, "--html", disclosed, "--out", filepath.Join(link, "same-disclosed"))
	assert.Equal(t, 2, code)
	assert.Equal(t, "capsulectl: --out "+filepath.Join(link, "same-disclosed")+" is where --html just wrote the page; the bundle JSON was not written, but this disclosure is already on record; running it again records a second one; pass another path for --out\n", stderr)
	assert.Equal(t, entries+1, p.logEntries(), "the message says the disclosure is on record")

	// The same path spelled twice is refused before anything runs.
	for _, verb := range []string{"bundle", "disclose"} {
		both := filepath.Join(dir, verb+"-both")
		spelled := dir + "/./" + verb + "-both"
		code, stdout, stderr = p.run(verb, "--profile", "rep", "--root", root, "--html", both, "--out", spelled)
		assert.Equal(t, 2, code)
		want = "--out and --html both name " + spelled + "; nothing was written or recorded; give them different paths"
		assert.Equal(t, "capsulectl: "+want+"\n", stderr)
		assert.Equal(t, want, printedErrorObject(t, stdout)["error"])
		assert.NoFileExists(t, both)
		assert.Equal(t, entries+1, p.logEntries(), "no second disclosure goes on record")
	}
}

// Only the core forwards a page line: capsulectl presentation takes build and
// list, and a core command named after it is not a command of the plugin, also
// when the page-line mark is inherited from the environment.
func TestRealPluginRunsNoHiddenCoreCommandOnItsOwn(t *testing.T) {
	p := newE2EProfile(t)
	p.installPlugin()
	root := p.publish("check-config", sealRequest("check-config", `{"check":"config file","result":"same"}`))
	p.checkpoint()
	entries := p.logEntries()
	for _, inherited := range []string{"", "1"} {
		t.Run("CAPSULECTL_PAGE_LINE="+inherited, func(t *testing.T) {
			p.env = append(p.env, "CAPSULECTL_PAGE_LINE="+inherited)
			code, stdout, stderr := p.run("presentation", "disclose", "--profile", "rep", "--root", root, "--out", filepath.Join(t.TempDir(), "d.json"))
			assert.NotEqual(t, 0, code, stdout)
			assert.Contains(t, stderr, "disclose is not a command of capsulectl presentation")
			assert.Equal(t, entries, p.logEntries(), "no disclosure goes on record")
		})
	}
}

// An unknown verb through the real launcher execs the built plugin, whose own
// command tree names the verbs it has (capsule-cli#824).
func TestRealPluginUnknownVerbListsTheVerbs(t *testing.T) {
	p := newE2EProfile(t)
	p.installPlugin()
	for _, word := range []string{"nope", "NOPE"} {
		code, stdout, stderr := p.run("presentation", word)
		assert.Equal(t, 2, code, stdout+stderr)
		assert.Contains(t, stdout+stderr, "capsulectl presentation commands: build, list;")
		assert.NotContains(t, stdout+stderr, "plugin install")
	}
	code, _, stderr := p.run("presentation", "build", "--bogus")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "presentation build has no flag --bogus")
}

// A forwarded refusal names the command the user ran, and a missing plugin is
// not the answer to a help request or to a profile problem.
func TestRealPluginForwardedRefusalsNameTheCommandTheUserRan(t *testing.T) {
	p := newE2EProfile(t)
	root := p.publish("check-config", sealRequest("check-config", `{"check":"config file","result":"same"}`))
	p.checkpoint()
	page := filepath.Join(t.TempDir(), "x.html")

	code, stdout, stderr := p.run("bundle", "--profile", "rep", "--root", root, "--html", page, "--help=true")
	assert.Equal(t, 0, code, stderr)
	assert.Contains(t, stdout+stderr, "Usage:")

	code, _, stderr = p.run("presentation", "build")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "capsulectl plugin install ./capsulectl-presentation")

	p.installPlugin()
	code, _, stderr = p.run("bundle", "--profile", "rep", "--root", root, "--html", page, "extra")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "capsulectl: bundle takes no positional arguments")
	assert.NoFileExists(t, page)

	// The last --help value decides: a later --help=false leaves a page line a page line.
	code, stdout, stderr = p.run("bundle", "--profile", "rep", "--root", root, "--html", page, "--help=true", "--help=false")
	assert.Equal(t, 0, code, stdout+stderr)
	assert.FileExists(t, page)
}
