package settlementplugin

import (
	"bytes"
	"crypto"
	"crypto/mldsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/action-state-group/agent-action-capsule/go/canonical"
	"github.com/action-state-group/agent-action-capsule/go/cosekey"
	emit "github.com/action-state-group/capsule-evidence/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mldsaParty struct {
	identity emit.SigningIdentity
	key      cosekey.Key
}

func newMLDSAParty(t *testing.T, seedByte byte) mldsaParty {
	t.Helper()
	private, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), bytes.Repeat([]byte{seedByte}, 32))
	require.NoError(t, err)
	identity, err := emit.NewMLDSA65SigningIdentity(private)
	require.NoError(t, err)
	return mldsaParty{identity: identity, key: cosekey.Key{Kty: cosekey.KtyAKP, Alg: cosekey.AlgMLDSA65, Pub: identity.PublicKey()}}
}

func (p mldsaParty) thumbprint() string {
	return hex.EncodeToString(cosekey.Thumbprint(p.key, crypto.SHA256))
}

// coseKeyFile writes the party's public COSE_Key as CBOR: {1: 7, 3: -49, -1: pub}.
func (p mldsaParty) coseKeyFile(t *testing.T) string {
	t.Helper()
	data := append([]byte{0xa3, 0x01, 0x07, 0x03, 0x38, 0x30, 0x20, 0x59, byte(len(p.key.Pub) >> 8), byte(len(p.key.Pub))}, p.key.Pub...)
	path := filepath.Join(t.TempDir(), "key.cbor")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

// writeMLDSADeal writes the two-sided agreed vector case with every leg
// re-signed by its sealer role's ML-DSA key, and returns the command's
// arguments with the role policy naming the thumbprints.
func writeMLDSADeal(t *testing.T, payer, payee mldsaParty) (args []string, roles []string) {
	t.Helper()
	raw, err := os.ReadFile("../settlement/testdata/vectors/cases.json")
	require.NoError(t, err)
	var file struct {
		Cases []settlementVectorCase `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(raw, &file))
	dir := t.TempDir()
	args = []string{"settlement", "status", "--payer-key", payer.thumbprint(), "--payee-key", payee.thumbprint()}
	for _, c := range file.Cases {
		if c.ID != "pos-x402-two-sided-agreed" {
			continue
		}
		for _, r := range c.Records {
			var capsule map[string]any
			decoder := json.NewDecoder(bytes.NewReader(r.Capsule))
			decoder.UseNumber()
			require.NoError(t, decoder.Decode(&capsule))
			signer, role := payer, "payer"
			if capsule["settlement"].(map[string]any)["sealer_role"] == "payee" {
				signer, role = payee, "payee"
			}
			roles = append(roles, role)
			encoded, err := canonical.JCS(capsule)
			require.NoError(t, err)
			envelope, err := emit.Sign(emit.BuiltPayload{CapsuleID: capsule["capsule_id"].(string), Value: capsule, JSON: encoded}, signer.identity)
			require.NoError(t, err)
			capsule["signature"] = hex.EncodeToString(envelope)
			capsule["key_id"] = hex.EncodeToString(signer.identity.KeyID())
			data, err := json.Marshal(capsule)
			require.NoError(t, err)
			path := filepath.Join(dir, r.Label+".json")
			require.NoError(t, os.WriteFile(path, data, 0o600))
			args = append(args, "--leg", path)
		}
		for i, w := range c.WrappedObjects {
			path := filepath.Join(dir, "object-"+string(rune('a'+i)))
			octets, err := base64.RawURLEncoding.DecodeString(w.OctetsB64u)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, octets, 0o600))
			args = append(args, "--object", path)
		}
		return args, roles
	}
	t.Fatal("no vector case")
	return nil, nil
}

func TestSettlementStatusReadsAnMLDSADealPaidWithCandidateKeyFiles(t *testing.T) {
	payer, payee := newMLDSAParty(t, 1), newMLDSAParty(t, 2)
	args, roles := writeMLDSADeal(t, payer, payee)
	args = append(args, "--candidate-key-file", payer.coseKeyFile(t), "--candidate-key-file", payee.coseKeyFile(t))
	result, err := runSettlementStatusCmd(t, args)
	require.NoError(t, err)
	assert.True(t, result.Settlement.Conforming)
	assert.Equal(t, "agreed", result.Settlement.Settlements[0].PaymentState)
	require.Len(t, result.Settlement.Legs, len(roles))
	for i, l := range result.Settlement.Legs {
		want := payer.thumbprint()
		if roles[i] == "payee" {
			want = payee.thumbprint()
		}
		assert.Equal(t, want, l.AuthenticatedKey, "leg %d", i)
	}
}

func TestSettlementStatusWithoutTheKeyFileLeavesAnMLDSALegUnresolved(t *testing.T) {
	payer, payee := newMLDSAParty(t, 1), newMLDSAParty(t, 2)
	args, _ := writeMLDSADeal(t, payer, payee)
	args = append(args, "--candidate-key-file", payer.coseKeyFile(t)) // the payee's key is not covered
	result, err := runSettlementStatusCmd(t, args)
	require.Error(t, err)
	assert.False(t, result.Settlement.Conforming)
	for _, s := range result.Settlement.Settlements {
		assert.NotEqual(t, "agreed", s.PaymentState)
	}
	out, _ := invoke(t, "", args...)
	assert.Contains(t, out, "envelope_key_unresolved")
}

func TestSettlementStatusCandidateKeyFileErrors(t *testing.T) {
	args := writeSettlementCase(t, "pos-x402-one-sided-payee", nil, nil)
	notKey := filepath.Join(t.TempDir(), "notkey")
	require.NoError(t, os.WriteFile(notKey, []byte("not a cose key"), 0o600))
	_, err := invoke(t, "", append(args, "--candidate-key-file", notKey)...)
	assert.ErrorContains(t, err, "--candidate-key-file")
	_, err = invoke(t, "", append(args, "--candidate-key-file", filepath.Join(t.TempDir(), "missing"))...)
	assert.Error(t, err)
	// A COSE_Key carrying private material (an AKP priv, label -2) is refused.
	private := []byte{0xa3, 0x01, 0x07, 0x03, 0x38, 0x30, 0x21, 0x41, 0x00}
	privatePath := filepath.Join(t.TempDir(), "private.cbor")
	require.NoError(t, os.WriteFile(privatePath, private, 0o600))
	_, err = invoke(t, "", append(args, "--candidate-key-file", privatePath)...)
	assert.ErrorContains(t, err, "private key material")
}

func TestSettlementStatusKeyPolicyHelpNamesBothKeyForms(t *testing.T) {
	out, err := invoke(t, "", "settlement", "status", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "COSE Key Thumbprint of an ML-DSA key (SHA-256, 64 characters; for ML-DSA-87 also SHA-384, 96)")
	assert.Contains(t, out, "--candidate-key-file")
}
