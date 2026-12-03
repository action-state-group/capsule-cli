package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// printedErrorObject is the error object a failed run prints on stdout.
func printedErrorObject(t *testing.T, out string) map[string]any {
	t.Helper()
	var obj map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &obj), out)
	assert.Equal(t, "error", obj["voice"])
	return obj
}

// disclose (and bundle) onto an output file that already exists refuse it by
// name and say what to do, before anything is built or put on record, and
// leave its bytes as they were (capsule-cli#707).
func TestDiscloseOntoAnExistingFileNamesItAndTheFix(t *testing.T) {
	d := newDisclosureProfile(t)
	root := d.publish("check-config", `{"check":"config file","result":"same"}`)
	d.checkpoint()
	for _, verb := range []string{"disclose", "bundle"} {
		t.Run(verb, func(t *testing.T) {
			for _, flag := range []string{"--out", "--html"} {
				t.Run(flag, func(t *testing.T) {
					dir := t.TempDir()
					path := filepath.Join(dir, "existing")
					before := []byte("someone else's file\n")
					require.NoError(t, os.WriteFile(path, before, 0o600))
					other := filepath.Join(dir, "other")
					args := []string{verb, "--profile", "rep", "--root", root, flag, path}
					if flag == "--html" {
						args = append(args, "--out", other)
					} else {
						args = append(args, "--html", other)
					}
					entries := len(d.logIDs())
					code, out, stderr := runCapsulectl(t, args...)
					assert.Equal(t, 2, code)
					want := flag + " " + path + " already exists; nothing was written or recorded; move it or pass another path"
					assert.Equal(t, "capsulectl: "+want+"\n", stderr)
					assert.Equal(t, want, printedErrorObject(t, out)["error"])
					after, err := os.ReadFile(path)
					require.NoError(t, err)
					assert.Equal(t, before, after, "the existing file is not overwritten")
					assert.NoFileExists(t, other, "the other output is not written either")
					assert.Len(t, d.logIDs(), entries, "no disclosure goes on record")
				})
			}
		})
	}

	// A directory of the output that cannot be made is not reported as an
	// existing output file.
	dangling := filepath.Join(t.TempDir(), "dangling")
	require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "gone"), dangling))
	code, out, stderr := runCapsulectl(t, "bundle", "--profile", "rep", "--root", root, "--out", filepath.Join(dangling, "b.json"))
	assert.Equal(t, 1, code, out)
	assert.NotContains(t, stderr, "already exists")
	assert.NotContains(t, stderr, "created by another process")
}

// bundle with a page the gate refuses still writes its JSON and exits with
// the page refusal, whatever is at the --html path, since no page is written
// there; disclose stops at the refusal. Outputs that overlap are refused
// before anything is recorded (capsule-cli#707).
func TestBundleOutputChecksKeepThePageRefusalFallback(t *testing.T) {
	d := newDisclosureProfile(t)
	root := d.publish("check-config", `{"check":"config file","result":"same"}`)
	d.checkpoint()
	refusal := Hint(ErrPartial, "no page written: its report would show 0 of 1 rows, because the records its rows cite are not in this bundle")
	gate := bundlePageGate
	bundlePageGate = func(map[string]interface{}) error { return refusal }
	t.Cleanup(func() { bundlePageGate = gate })

	dir := t.TempDir()
	html := filepath.Join(dir, "existing.html")
	require.NoError(t, os.WriteFile(html, []byte("x"), 0o600))
	out := filepath.Join(dir, "b.json")
	code, stdout, stderr := runCapsulectl(t, "bundle", "--profile", "rep", "--root", root, "--html", html, "--out", out)
	assert.Equal(t, 3, code, stdout)
	assert.Equal(t, "capsulectl: "+ErrPartial.Error()+": no page written: its report would show 0 of 1 rows, because the records its rows cite are not in this bundle\n", stderr)
	assert.FileExists(t, out, "the JSON is still written")

	entries := len(d.logIDs())
	code, _, stderr = runCapsulectl(t, "disclose", "--profile", "rep", "--root", root, "--html", html, "--out", filepath.Join(dir, "d.json"))
	assert.Equal(t, 3, code)
	assert.Contains(t, stderr, "no page written")
	assert.Len(t, d.logIDs(), entries, "no disclosure goes on record")
	bundlePageGate = gate

	for _, pair := range [][2]string{
		{filepath.Join(dir, "same"), filepath.Join(dir, ".", "same")},
		{filepath.Join(dir, "page"), filepath.Join(dir, "page", "b.json")},
		{filepath.Join(dir, "json", "p.html"), filepath.Join(dir, "json")},
	} {
		code, stdout, stderr := runCapsulectl(t, "disclose", "--profile", "rep", "--root", root, "--html", pair[0], "--out", pair[1])
		assert.Equal(t, 2, code)
		want := "--html " + pair[0] + " and --out " + pair[1] + " overlap; nothing was written or recorded; pass two separate files"
		assert.Equal(t, "capsulectl: "+want+"\n", stderr)
		assert.Equal(t, want, printedErrorObject(t, stdout)["error"])
		assert.NoFileExists(t, pair[0])
		assert.Len(t, d.logIDs(), entries, "no disclosure goes on record")
	}

	// A file name with a newline or an escape is shown escaped: one line.
	odd := filepath.Join(dir, "a\nb\x1b[31m")
	require.NoError(t, os.WriteFile(odd, []byte("x"), 0o600))
	code, stdout, stderr = runCapsulectl(t, "bundle", "--profile", "rep", "--root", root, "--out", odd)
	assert.Equal(t, 2, code)
	want := "--out " + strconv.Quote(odd) + " already exists; nothing was written or recorded; move it or pass another path"
	assert.Equal(t, "capsulectl: "+want+"\n", stderr)
	assert.Equal(t, want, printedErrorObject(t, stdout)["error"])
}

// An output file another process creates after the check, before the write,
// is named by the write's own refusal; other write errors pass through.
func TestExistingOutputNamesOnlyTheRefusedLink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "b.json")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	err := existingOutput("--out", path, false, AtomicFile(path, []byte("y"), false))
	assert.Equal(t, 2, ExitCode(err))
	assert.Equal(t, "--out "+path+" was created by another process while this one ran; nothing was overwritten; pass another path", SafeError(err))

	err = existingOutput("--out", path, true, AtomicFile(path, []byte("y"), false))
	assert.Equal(t, "--out "+path+" was created by another process while this one ran; nothing was overwritten, but this disclosure is already on record, and a repeat records another", SafeError(err))

	other := &os.PathError{Op: "mkdir", Path: dir, Err: os.ErrExist}
	assert.Same(t, error(other), existingOutput("--out", path, true, other))
}

// An input refusal names the input or profile setting at fault without the
// class text before it; one with no shown reason stays redacted
// (capsule-cli#707).
func TestInputRefusalLeadsWithItsCause(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("CAPSULECTL_PLUGIN_API", "")
	code, out, stderr := runCapsulectl(t, "get")
	assert.Equal(t, 2, code)
	want := "capsulectl get needs --profile NAME (see `capsulectl profile list`)"
	assert.Equal(t, "capsulectl: "+want+"\n", stderr)
	obj := printedErrorObject(t, out)
	assert.Equal(t, want, obj["error"])
	assert.True(t, strings.HasSuffix(obj["say"].(string), "\n"+BuiltinWording().Entries["say.error.cause.input"]), obj["say"])

	// A configuration error with no safe hint prints the class alone: no
	// underlying error text.
	secret := errors.New("dial tcp 10.0.0.1:3306: password do-not-print-me")
	err := errors.Join(ErrInput, secret)
	assert.Equal(t, 2, ExitCode(err))
	assert.Equal(t, "invalid input or profile configuration", SafeError(err))
	// A hint of another class keeps its class text.
	assert.Equal(t, ErrConflict.Error()+": pass another id", SafeError(Hint(ErrConflict, "pass another id")))
}
