package presentationplugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/stretchr/testify/require"
)

func init() {
	// The plugin's own process registers the page builder; so does this test
	// binary, so `bundle --html` runs in process.
	cli.ExtendBundle(cli.BundleExtension{Page: BuildPage})
}

// invoke runs the capsulectl tree with this plugin's `presentation` group
// mounted, as the host mounts the plugin, and returns what it printed.
func invoke(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	c := cli.NewCommandWith(presentationCommands())
	var out bytes.Buffer
	c.SetIn(bytes.NewReader([]byte(input)))
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs(args)
	err := c.ExecuteContext(t.Context())
	return out.String(), err
}

// pluginRoot is a fresh trusted plugin root for the test.
func pluginRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o755))
	t.Setenv("CAPSULECTL_PLUGIN_ROOTS", root)
	return root
}

func writeLauncher(t *testing.T, dir, name, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(body), 0o755))
	require.NoError(t, os.Chmod(path, mode))
	return path
}

func writeBundle(t *testing.T, value interface{}) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "bundle.json")
	require.NoError(t, os.WriteFile(path, encoded, 0o600))
	return path
}

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type presentationFixture struct {
	manifest map[string]any
	files    map[string][]byte
	entries  []map[string]any
}

var (
	fixtureScript  = []byte(`globalThis.exampleView = 1;`)
	fixtureStyle   = []byte(`.example { color: inherit; }`)
	fixtureWording = []byte(`{"wording_pack_version": "aac.wording-pack/v0", "id": "org.example.view.wording/v0", "locale": "en", "entries": {"heading.l0": "What matters"}}`)
)

func moduleSlotFixture() presentationFixture {
	return presentationFixture{
		manifest: map[string]any{
			"spec_version": "aac.presentation-manifest/v0", "id": "org.example.view/v0",
			"presentation_api": "aac.presentation-api/v0", "runtime_min": "0.1.0",
			"trust_class": "trusted-executable", "requires": map[string]any{"bundle_kind": "evidence-bundle/v2"},
			"audiences": []any{"*"}, "formats": []any{"html"}, "fallback": false, "priority": 1,
			"executable": map[string]any{"carrier": "module-slot", "script_sha256": hexSHA256(fixtureScript),
				"style_sha256": []any{hexSHA256(fixtureStyle)}, "wording_sha256": hexSHA256(fixtureWording)},
		},
		files: map[string][]byte{"view.js": fixtureScript, "view.css": fixtureStyle, "wording.json": fixtureWording},
		entries: []map[string]any{
			{"role": "script", "path": "view.js", "sha256": hexSHA256(fixtureScript)},
			{"role": "style", "path": "view.css", "sha256": hexSHA256(fixtureStyle)},
			{"role": "wording", "path": "wording.json", "sha256": hexSHA256(fixtureWording)},
		},
	}
}

func presentationPlugin(t *testing.T, root, name string, p presentationFixture) {
	t.Helper()
	presentationPlugins(t, root, name, p)
}

func presentationPlugins(t *testing.T, root, name string, fixtures ...presentationFixture) {
	t.Helper()
	declared := []any{}
	for _, p := range fixtures {
		writeFixtureFiles(t, root, p)
		declared = append(declared, map[string]any{"manifest": p.manifest, "files": p.entries})
	}
	meta, err := json.Marshal(map[string]any{
		"name": name, "vendor": "Example", "version": "1.0.0", "plugin_api": cli.PluginAPI, "subcommands": []any{"decide"},
		"presentations": declared,
	})
	require.NoError(t, err)
	body := "#!/bin/sh\nif [ \"$1\" = cli-plugin-metadata ]; then cat <<'JSON'\n" + string(meta) + "\nJSON\nexit 0; fi\necho ran\n"
	writeLauncher(t, root, "capsulectl-"+name, body, 0o755)
}

func writeFixtureFiles(t *testing.T, root string, p presentationFixture) {
	t.Helper()
	for file, body := range p.files {
		path := filepath.Join(root, file)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		for dir := filepath.Dir(path); dir != root; dir = filepath.Dir(dir) {
			require.NoError(t, os.Chmod(dir, 0o755)) // MkdirAll takes the umask
		}
		require.NoError(t, os.WriteFile(path, body, 0o644))
		require.NoError(t, os.Chmod(path, 0o644))
	}
}

func trustPresentationsIn(t *testing.T, root string) {
	t.Helper()
	old := cli.PresentationRoots
	cli.PresentationRoots = func() []string { return []string{root} }
	t.Cleanup(func() { cli.PresentationRoots = old })
}
