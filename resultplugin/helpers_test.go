package resultplugin

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/action-state-group/capsule-evidence/go/artifact"
	"github.com/action-state-group/checkpointed-local-log/go/cll"
	"github.com/stretchr/testify/require"
)

// invoke runs the capsulectl tree with this plugin's `result` group mounted,
// as the host mounts the plugin, and returns what it printed. Page commands
// run in the real presentation plugin, which installPresentationPlugin puts
// on a plugin root.
func invoke(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	c := cli.NewCommandWith(resultCommand())
	var out bytes.Buffer
	c.SetIn(strings.NewReader(input))
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs(args)
	err := c.ExecuteContext(t.Context())
	return out.String(), err
}

func pluginRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o755))
	t.Setenv("CAPSULECTL_PLUGIN_ROOTS", root)
	return root
}

var (
	presentationBinDir  string
	presentationBinOnce sync.Once
	presentationBinErr  error
)

// presentationBinary builds the real presentation plugin once per test run.
func presentationBinary(t *testing.T) string {
	t.Helper()
	presentationBinOnce.Do(func() {
		if presentationBinDir, presentationBinErr = os.MkdirTemp("", "capsulectl-presentation-"); presentationBinErr != nil {
			return
		}
		cmd := exec.Command("go", "build", "-o", filepath.Join(presentationBinDir, "capsulectl-presentation"), "../cmd/capsulectl-presentation")
		if out, err := cmd.CombinedOutput(); err != nil {
			presentationBinErr = errors.New("go build: " + string(out))
		}
	})
	require.NoError(t, presentationBinErr)
	return filepath.Join(presentationBinDir, "capsulectl-presentation")
}

func installPresentationPlugin(t *testing.T) string {
	t.Helper()
	bin, err := os.ReadFile(presentationBinary(t))
	require.NoError(t, err)
	root := pluginRoot(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "capsulectl-presentation"), bin, 0o755))
	return root
}

func TestMain(m *testing.M) {
	code := m.Run()
	if presentationBinDir != "" {
		os.RemoveAll(presentationBinDir)
	}
	os.Exit(code)
}

func readRecord(path string) (artifact.Record, error) {
	var r artifact.Record
	raw, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(raw, &r)
}

func appendRecord(ctx context.Context, log cll.Backend, capsuleID string) (cll.Entry, error) {
	id, err := hex.DecodeString(capsuleID)
	if err != nil {
		return cll.Entry{}, err
	}
	result, err := log.Append(ctx, cll.AppendInput{Value: id, AppendedAt: time.Now().UTC()})
	if err != nil {
		return cll.Entry{}, err
	}
	return result.Entry, nil
}

// disclosureProfile is a SQLite profile with a log and a checkpoint key, and
// a run helper for its commands.
type disclosureProfile struct {
	t   *testing.T
	dir string
	n   int
}

func newDisclosureProfile(t *testing.T) *disclosureProfile {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	d := &disclosureProfile{t: t, dir: dir}
	seed := filepath.Join(dir, "seed")
	public := d.run("key", "generate", "--output", seed)["public_key"].(string)
	d.run("profile", "create", "--name", "rep", "--type", "sqlite", "--sqlite-path", filepath.Join(dir, "store.db"),
		"--operator", "Example Operator", "--signing-key-file", seed, "--trusted-key", public,
		"--log-id", "rep-log", "--checkpoint-signing-key-file", seed, "--checkpoint-trusted-key", public)
	d.run("store", "init", "--profile", "rep")
	return d
}

func (d *disclosureProfile) run(args ...string) map[string]any {
	d.t.Helper()
	out, err := invoke(d.t, "", args...)
	require.NoError(d.t, err, out)
	var v map[string]any
	require.NoError(d.t, json.Unmarshal([]byte(out), &v), out)
	return v
}

func (d *disclosureProfile) publish(name, payload string) string {
	d.t.Helper()
	path := filepath.Join(d.dir, name+".json")
	require.NoError(d.t, os.WriteFile(path, []byte(fmt.Sprintf(`{"spec_version":"capsule-seal-request/v1","capsule":{"ActionID":%q,"ActionType":"fyi","Operator":"example-operator","Developer":"example-developer","Timestamp":"2026-10-07T00:00:00Z"},"payload":%s}`, name, payload)), 0o600))
	return d.run("publish", "--profile", "rep", "--request", path)["capsule_id"].(string)
}

func (d *disclosureProfile) checkpoint() {
	d.t.Helper()
	d.run("cll", "checkpoint", "create", "--profile", "rep")
}

func (d *disclosureProfile) logIDs() []string {
	d.t.Helper()
	var ids []string
	for _, e := range d.run("cll", "list", "--profile", "rep")["entries"].([]any) {
		ids = append(ids, e.(map[string]any)["capsule_id"].(string))
	}
	return ids
}

// invokeHost runs the plain capsulectl host, which discovers the plugins on
// the plugin root, for the page commands the presentation plugin runs.
func invokeHost(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	oldArgs := os.Args
	os.Args = append([]string{"capsulectl"}, args...)
	defer func() { os.Args = oldArgs }()
	c := cli.NewCommand()
	var out bytes.Buffer
	c.SetIn(strings.NewReader(input))
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs(args)
	err := c.ExecuteContext(t.Context())
	return out.String(), err
}

// report runs bundle or disclose for root into a new file and returns its path.
func (d *disclosureProfile) report(verb, root string) string {
	d.t.Helper()
	d.n++
	path := filepath.Join(d.dir, fmt.Sprintf("%d-%s.json", d.n, verb))
	out, err := invoke(d.t, "", verb, "--profile", "rep", "--root", root, "--out", path)
	require.NoError(d.t, err, "%s #%d: %s", verb, d.n, out)
	return path
}
