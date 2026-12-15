package presentationplugin

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/hex"
	"path/filepath"
	"testing"

	emit "github.com/action-state-group/capsule-evidence/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
)

// mldsaStore is a sqlite profile "pq" trusting one ML-DSA-65 key, with one
// record signed by it, checkpointed. It returns the record's Capsule ID.
func mldsaStore(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	require.NoError(t, err)
	identity, err := emit.NewMLDSA65SigningIdentity(key)
	require.NoError(t, err)
	// disclose seals its own record with the profile's Ed25519 signing key,
	// so that key is listed too.
	p := cli.Profile{Name: "pq", Type: "sqlite", LogID: "pq-log", Namespace: "capsule", Operator: "op",
		TrustedKeys:     []string{hex.EncodeToString(public)},
		TrustedCOSEKeys: []string{"a30107033830205907a0" + hex.EncodeToString(identity.PublicKey())}}
	p.Connection.Database = filepath.Join(t.TempDir(), "store.db")
	p.Signing.Value = hex.EncodeToString(private.Seed())
	p.Checkpoint.Signing = p.Signing
	p.Checkpoint.TrustedKeys = []string{hex.EncodeToString(public)}
	require.NoError(t, cli.SaveProfile(p, false))
	out, err := invoke(t, "", "store", "init", "--profile", "pq")
	require.NoError(t, err, out)
	target, err := cli.OpenTarget(t.Context(), p, cli.UsePublication)
	require.NoError(t, err)
	request, err := cli.ParseRequest([]byte(`{"spec_version":"capsule-seal-request/v1","capsule":{"ActionID":"a","ActionType":"fyi","Operator":"op","Developer":"dev","Timestamp":"2026-09-08T00:00:00Z"},"payload":{"a":1}}`))
	require.NoError(t, err)
	record, err := cli.SealWith(request, identity)
	require.NoError(t, err)
	require.NoError(t, target.Close())
	raw := writeBundle(t, record)
	out, err = invoke(t, "", "cll", "append", "--capsule", raw, "--profile", "pq")
	require.NoError(t, err, out)
	out, err = invoke(t, "", "cll", "checkpoint", "create", "--profile", "pq")
	require.NoError(t, err, out)
	return record.CapsuleID
}

// The page checks Ed25519 signatures only (capsule-viewer#1066): it would
// show a good ML-DSA record as failed, so none is written.
func TestNoPageIsWrittenForAnMLDSABundle(t *testing.T) {
	root := mldsaStore(t)
	pluginRoot(t)
	dir := t.TempDir()
	page := filepath.Join(dir, "page.html")
	for _, command := range []string{"bundle", "disclose"} {
		out, err := invoke(t, "", command, "--root", root, "--html", page, "--profile", "pq")
		require.Error(t, err, out)
		assert.Contains(t, cli.SafeError(err), "a page cannot check ML-DSA signatures yet", command)
		assert.NoFileExists(t, page)
	}

	out, err := invoke(t, "", "permalink", "--root", root, "--profile", "pq")
	require.Error(t, err, out)
	assert.Contains(t, cli.SafeError(err), "a page cannot check ML-DSA signatures yet")
	assert.NotContains(t, out, "#")

	bundle := filepath.Join(dir, "bundle.json")
	out, err = invoke(t, "", "disclose", "--root", root, "--out", bundle, "--profile", "pq")
	require.NoError(t, err, out)
	out, err = invoke(t, "", "verify", "--bundle", bundle, "--profile", "pq")
	require.NoError(t, err, out)
	out, err = invoke(t, "", "presentation", "build", "--bundle", bundle, "--out", page, "--profile", "pq")
	assert.Error(t, err, out)
	assert.NoFileExists(t, page)
}
