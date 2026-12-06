package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	aacbundle "github.com/action-state-group/agent-action-capsule/go/bundle"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The page renderer is the presentation plugin (cmd/capsulectl-presentation,
// capsule-cli#719): the core builds no page, so a test that writes one runs
// the real plugin binary, built once per test run, from a plugin root.
var (
	presentationBinDir  string
	presentationBinOnce sync.Once
	presentationBinErr  error
)

func presentationBinary(t *testing.T) string {
	t.Helper()
	presentationBinOnce.Do(func() {
		if presentationBinDir, presentationBinErr = os.MkdirTemp("", "capsulectl-presentation-"); presentationBinErr != nil {
			return
		}
		cmd := exec.Command("go", "build", "-o", filepath.Join(presentationBinDir, "capsulectl-presentation"), "../cmd/capsulectl-presentation")
		if out, err := cmd.CombinedOutput(); err != nil {
			presentationBinErr = &exec.ExitError{Stderr: out, ProcessState: cmd.ProcessState}
			t.Logf("go build: %s", out)
		}
	})
	require.NoError(t, presentationBinErr)
	return filepath.Join(presentationBinDir, "capsulectl-presentation")
}

func removePresentationBinary() {
	if presentationBinDir != "" {
		os.RemoveAll(presentationBinDir)
	}
}

// installPresentationPlugin puts the real presentation plugin on a fresh
// trusted plugin root and returns the root.
func installPresentationPlugin(t *testing.T) string {
	t.Helper()
	bin, err := os.ReadFile(presentationBinary(t))
	require.NoError(t, err)
	root := pluginRoot(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "capsulectl-presentation"), bin, 0o755))
	return root
}

const notInstalled = "this needs the capsulectl-presentation plugin, which is not installed"

// bundle --html writes the bundle as one self-contained page: the bundle
// embedded and the page runtime, which checks it offline.
func TestBundleHTMLWritesASelfCheckingPage(t *testing.T) {
	installPresentationPlugin(t)
	// A sqlite profile: a jsonl profile writes no page (page_gate_test.go).
	d := newDisclosureProfile(t)
	root := d.publish("check-config", `{"check":"config file","result":"same"}`)
	d.checkpoint()

	page := filepath.Join(t.TempDir(), "bundle.html")
	out, err := invoke(t, "", "bundle", "--profile", "rep", "--root", root, "--html", page)
	require.NoError(t, err, out)
	raw, err := os.ReadFile(page)
	require.NoError(t, err)
	html := string(raw)
	assert.NotRegexp(t, regexp.MustCompile(`(?i)<(script|link|img|iframe)[^>]+(src|href)=`), html, "nothing is fetched")
	embedded, err := json.Marshal(embeddedBundle(t, html))
	require.NoError(t, err)
	var stdout, inPage map[string]any
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(out)), &stdout))
	require.NoError(t, json.Unmarshal(embedded, &inPage))
	assert.Equal(t, stdout["records"], inPage["records"], "the page holds the bundle the command wrote")
	v := aacbundle.VerifyBundle(embeddedBundle(t, html))
	assert.Equal(t, "pass", v.IntervalCoverage.Status, v.IntervalCoverage.Findings)
	assert.Equal(t, "pass", v.PerRecordMembership.Status, v.PerRecordMembership.Findings)

	// The page's bootstrap carries the command that re-checks this very file
	// offline, and `verify --bundle` accepts that file.
	hint := "capsulectl verify --bundle " + shellQuote(page)
	assert.Contains(t, html, `"verifierHint":`+strconv.Quote(hint), "the page names the re-check command")
	_, err = invoke(t, "", "verify", "--bundle", page)
	require.NoError(t, err, "the command the page names runs")

	// An existing file is never overwritten; a permalink takes no --html.
	_, err = invoke(t, "", "bundle", "--profile", "rep", "--root", root, "--html", page)
	require.Error(t, err)
	_, err = invoke(t, "", "permalink", "--profile", "rep", "--root", root, "--html", filepath.Join(t.TempDir(), "x.html"))
	require.ErrorIs(t, err, ErrInput)
}

// embeddedBundle recovers the bundle the emitter embedded in the page.
func embeddedBundle(t *testing.T, html string) map[string]interface{} {
	t.Helper()
	text, ok, err := receiptBundleJSON([]byte(html))
	require.NoError(t, err)
	require.True(t, ok, "the page carries its bundle in a JSON element")
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
	require.NoError(t, err)
	b, ok := v.(map[string]interface{})
	require.True(t, ok)
	return b
}

// disclose --html with the plugin records the disclosure and writes the page;
// the same line without it refuses first: no page, no JSON, no disclosure on
// record, so installing the plugin and repeating records exactly one.
func TestDiscloseHTMLNeedsThePlugin(t *testing.T) {
	d := newDisclosureProfile(t)
	root := d.publish("check-config", `{"check":"config file","result":"same"}`)
	d.checkpoint()
	pluginRoot(t) // an empty trusted root: no plugin installed
	dir := t.TempDir()
	page, out := filepath.Join(dir, "d.html"), filepath.Join(dir, "d.json")
	entries := len(d.logIDs())

	args := []string{"disclose", "--profile", "rep", "--root", root, "--html", page, "--out", out}
	code, stdout, stderr := runCapsulectl(t, args...)
	assert.Equal(t, 2, code, stdout)
	assert.Contains(t, stderr, notInstalled)
	assert.Contains(t, stderr, "capsulectl plugin install ./capsulectl-presentation", "the refusal names the fix")
	assert.NoFileExists(t, page)
	assert.NoFileExists(t, out)
	assert.Len(t, d.logIDs(), entries, "no disclosure goes on record")

	installPresentationPlugin(t)
	code, stdout, stderr = runCapsulectl(t, args...)
	require.Equal(t, 0, code, stdout+stderr)
	assert.FileExists(t, page)
	assert.FileExists(t, out)
	assert.Len(t, d.logIDs(), entries+1, "the disclosure is on record once")
}

// bundle --html without the plugin writes nothing either, the --out file
// included: the refusal comes before the command reads anything.
func TestBundleHTMLNeedsThePlugin(t *testing.T) {
	d := newDisclosureProfile(t)
	root := d.publish("check-config", `{"check":"config file","result":"same"}`)
	d.checkpoint()
	pluginRoot(t)
	dir := t.TempDir()
	page, out := filepath.Join(dir, "b.html"), filepath.Join(dir, "b.json")
	code, stdout, stderr := runCapsulectl(t, "bundle", "--profile", "rep", "--root", root, "--html", page, "--out", out)
	assert.Equal(t, 2, code, stdout)
	assert.Contains(t, stderr, notInstalled)
	assert.NoFileExists(t, page)
	assert.NoFileExists(t, out)

	// A bundle without --html never needs the plugin.
	code, stdout, stderr = runCapsulectl(t, "bundle", "--profile", "rep", "--root", root, "--out", out)
	assert.Equal(t, 0, code, stdout+stderr)
}

// A launcher that exists but is refused (here: it fails its handshake) is
// named as refused, and nothing is written.
func TestHTMLWithARefusedPluginWritesNothing(t *testing.T) {
	d := newDisclosureProfile(t)
	root := d.publish("check-config", `{"check":"config file","result":"same"}`)
	d.checkpoint()
	writeLauncher(t, pluginRoot(t), "capsulectl-presentation", "#!/bin/sh\nexit 3\n", 0o755)
	dir := t.TempDir()
	page := filepath.Join(dir, "d.html")
	entries := len(d.logIDs())
	code, stdout, stderr := runCapsulectl(t, "disclose", "--profile", "rep", "--root", root, "--html", page)
	assert.Equal(t, 2, code, stdout)
	assert.Contains(t, stderr, "capsulectl-presentation")
	assert.NotContains(t, stderr, notInstalled+": install")
	assert.NoFileExists(t, page)
	assert.Len(t, d.logIDs(), entries)
}

// The core hands the raw command line, not a rebuilt one, to the plugin: a
// quoted comma value that the core would refuse stays one value, and the
// selected profile travels both as the flag and in the environment.
func TestHTMLForwardsTheRawCommandLine(t *testing.T) {
	d := newDisclosureProfile(t)
	root := d.publish("check-config", `{"check":"config file","result":"same"}`)
	d.checkpoint()
	pluginDir := pluginRoot(t)
	record := filepath.Join(t.TempDir(), "record")
	body := "#!/bin/sh\nif [ \"$1\" = cli-plugin-metadata ]; then echo '{\"name\":\"presentation\",\"vendor\":\"t\",\"version\":\"1\",\"plugin_api\":\"" + PluginAPI + "\"}'; exit 0; fi\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + record + "\nprintf 'profile=%s\\n' \"$CAPSULECTL_PROFILE\" >> " + record + "\n"
	writeLauncher(t, pluginDir, "capsulectl-presentation", body, 0o755)
	args := []string{"disclose", "--root", root, "--suppress", `"agent_input,agent_output"`, "--html", filepath.Join(t.TempDir(), "x.html"), "--profile", "rep"}
	code, stdout, stderr := runCapsulectl(t, args...)
	require.Equal(t, 0, code, stdout+stderr)
	got, err := os.ReadFile(record)
	require.NoError(t, err)
	assert.Equal(t, strings.Join(args, "\n")+"\nprofile=rep\n", string(got))
}

// No profile selected: the command says so itself; the plugin is not asked.
// A profile whose log a plugin keeps never builds a page, so --html there is
// the command's own refusal, not a plugin forward.
func TestHTMLIsNotForwardedWhenNoPageCanBeBuilt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	pluginRoot(t)
	code, stdout, stderr := runCapsulectl(t, "bundle", "--root", "x", "--html", filepath.Join(t.TempDir(), "x.html"))
	assert.NotEqual(t, 0, code, stdout)
	assert.NotContains(t, stderr, notInstalled)
}
