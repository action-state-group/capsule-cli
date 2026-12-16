package settlement

import (
	"bytes"
	"crypto"
	"crypto/mldsa"
	"encoding/hex"
	"testing"

	"github.com/action-state-group/agent-action-capsule/go/canonical"
	"github.com/action-state-group/agent-action-capsule/go/cosekey"
	emit "github.com/action-state-group/capsule-evidence/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mldsaSigner is one party's ML-DSA identity and what a verifier holds of it.
type mldsaSigner struct {
	identity emit.SigningIdentity
	key      cosekey.Key
	thumbOf  string // the hex SHA-256 COSE Key Thumbprint Result.Keys names it by
}

func newMLDSASigner(t *testing.T, params mldsa.Parameters, seedByte byte, cnsa2 bool) mldsaSigner {
	t.Helper()
	private, err := mldsa.NewPrivateKey(params, bytes.Repeat([]byte{seedByte}, 32))
	require.NoError(t, err)
	var identity emit.SigningIdentity
	var alg int64
	if params == mldsa.MLDSA87() {
		identity, err = emit.NewMLDSA87SigningIdentity(private)
		alg = cosekey.AlgMLDSA87
	} else {
		identity, err = emit.NewMLDSA65SigningIdentity(private)
		alg = cosekey.AlgMLDSA65
	}
	require.NoError(t, err)
	if cnsa2 {
		identity, err = identity.WithCNSA2()
		require.NoError(t, err)
	}
	key := cosekey.Key{Kty: cosekey.KtyAKP, Alg: alg, Pub: identity.PublicKey()}
	return mldsaSigner{identity: identity, key: key, thumbOf: hex.EncodeToString(cosekey.Thumbprint(key, crypto.SHA256))}
}

// sealWith signs the leg's Capsule, content unchanged, under the signer.
func (f *fixture) sealWith(label string, signer mldsaSigner) {
	f.t.Helper()
	l := f.leg(label)
	id, _ := l.Capsule["capsule_id"].(string)
	encoded, err := canonical.JCS(l.Capsule)
	require.NoError(f.t, err)
	l.Envelope, err = emit.Sign(emit.BuiltPayload{CapsuleID: id, Value: l.Capsule, JSON: encoded}, signer.identity)
	require.NoError(f.t, err)
}

// mldsaDeal is the two-sided agreed case with every leg re-signed by its
// sealer role's ML-DSA key and the key policy naming the thumbprints.
func mldsaDeal(t *testing.T, payer, payee mldsaSigner) *fixture {
	t.Helper()
	f := newFixture(t, "pos-x402-two-sided-agreed")
	for i := range f.in.Legs {
		role := f.in.Legs[i].Capsule["settlement"].(map[string]any)["sealer_role"].(string)
		signer := payer
		if role == RolePayee {
			signer = payee
		}
		f.sealWith(f.in.Legs[i].Label, signer)
	}
	f.in.Policy = map[string][]string{RolePayer: {payer.thumbOf}, RolePayee: {payee.thumbOf}}
	return f
}

func TestAnMLDSALegReadsPaidWithItsCandidateKey(t *testing.T) {
	payer := newMLDSASigner(t, mldsa.MLDSA65(), 1, false)
	payee := newMLDSASigner(t, mldsa.MLDSA65(), 2, false)
	f := mldsaDeal(t, payer, payee)
	f.in.Candidates = []cosekey.Key{payer.key, payee.key}
	result := Verify(f.in)
	assert.Empty(t, result.Failures)
	assert.True(t, result.Conforming)
	require.Len(t, result.Settlements, 1)
	assert.Equal(t, PaymentAgreed, result.Settlements[0].PaymentState)
	assert.Equal(t, "settled", result.Settlements[0].AgreedStatus)
	assert.Equal(t, "equal", result.Settlements[0].TermsAmount)
	assertLegKeys(t, f, result, payer, payee)
}

func TestAnMLDSA87LegWithASHA384KidIsNamedByTheSHA256Thumbprint(t *testing.T) {
	payer := newMLDSASigner(t, mldsa.MLDSA87(), 3, true)
	payee := newMLDSASigner(t, mldsa.MLDSA87(), 4, true)
	f := mldsaDeal(t, payer, payee)
	f.in.Candidates = []cosekey.Key{payer.key, payee.key}
	result := Verify(f.in)
	assert.Empty(t, result.Failures)
	assert.Equal(t, PaymentAgreed, result.Settlements[0].PaymentState)
	assertLegKeys(t, f, result, payer, payee)
}

func TestAnMLDSA87RolePolicyMayNameTheSHA384Thumbprint(t *testing.T) {
	payer := newMLDSASigner(t, mldsa.MLDSA87(), 3, true)
	payee := newMLDSASigner(t, mldsa.MLDSA87(), 4, true)
	f := mldsaDeal(t, payer, payee)
	f.in.Candidates = []cosekey.Key{payer.key, payee.key}
	f.in.Policy = map[string][]string{
		RolePayer: {hex.EncodeToString(cosekey.Thumbprint(payer.key, crypto.SHA384))},
		RolePayee: {hex.EncodeToString(cosekey.Thumbprint(payee.key, crypto.SHA384))},
	}
	result := Verify(f.in)
	assert.Empty(t, result.Failures)
	assert.Equal(t, PaymentAgreed, firstPayment(result))
}

func TestAnMLDSALegNoCandidateCoversIsEnvelopeKeyUnresolved(t *testing.T) {
	payer := newMLDSASigner(t, mldsa.MLDSA65(), 1, false)
	payee := newMLDSASigner(t, mldsa.MLDSA65(), 2, false)
	f := mldsaDeal(t, payer, payee)
	f.in.Candidates = []cosekey.Key{payer.key} // the payee's key is not covered
	result := Verify(f.in)
	assert.False(t, result.Conforming)
	var unresolved []string
	for _, r := range result.Failures {
		if r.Code == "envelope_key_unresolved" {
			unresolved = append(unresolved, r.Records...)
		}
	}
	assert.NotEmpty(t, unresolved)
	for _, r := range result.Failures {
		if r.Code == "envelope_key_unresolved" {
			for _, record := range r.Records {
				assert.Empty(t, authenticated(result, record), record)
			}
		}
	}
	assert.NotEqual(t, PaymentAgreed, firstPayment(result))
}

func TestWithoutCandidatesAnMLDSALegIsUnresolvedAndIsNotPaid(t *testing.T) {
	f := mldsaDeal(t, newMLDSASigner(t, mldsa.MLDSA65(), 1, false), newMLDSASigner(t, mldsa.MLDSA65(), 2, false))
	result := Verify(f.in)
	assert.Contains(t, codes(result.Failures), "envelope_key_unresolved")
	assert.NotEqual(t, PaymentAgreed, firstPayment(result))
}

func TestAnMLDSALegUnderTheWrongCandidateIsEnvelopeInvalid(t *testing.T) {
	payer := newMLDSASigner(t, mldsa.MLDSA65(), 1, false)
	payee := newMLDSASigner(t, mldsa.MLDSA65(), 2, false)
	f := mldsaDeal(t, payer, payee)
	f.in.Candidates = []cosekey.Key{payer.key, payee.key}
	// Corrupt one signature byte of the payee's observed leg: its kid still
	// selects the payee's candidate, which no longer verifies.
	l := f.leg("x402-payee-observed")
	l.Envelope = bytes.Clone(l.Envelope)
	l.Envelope[len(l.Envelope)-1] ^= 0xff
	result := Verify(f.in)
	assert.Contains(t, codes(result.Failures), "envelope_invalid")
	assert.NotEqual(t, PaymentAgreed, firstPayment(result))
}

func TestAnMLDSALegUnderARolePolicyThatDoesNotListItIsNotAuthorized(t *testing.T) {
	payer := newMLDSASigner(t, mldsa.MLDSA65(), 1, false)
	payee := newMLDSASigner(t, mldsa.MLDSA65(), 2, false)
	f := mldsaDeal(t, payer, payee)
	f.in.Candidates = []cosekey.Key{payer.key, payee.key}
	f.in.Policy = map[string][]string{RolePayer: {payer.thumbOf}, RolePayee: {payer.thumbOf}}
	result := Verify(f.in)
	assert.Contains(t, codes(result.Failures), "sealer_not_authorized_for_role")
}

func TestMixedEd25519AndMLDSALegsReadPaidWithoutAPolicy(t *testing.T) {
	payee := newMLDSASigner(t, mldsa.MLDSA65(), 2, false)
	f := newFixture(t, "pos-x402-two-sided-agreed")
	for i := range f.in.Legs {
		if f.in.Legs[i].Capsule["settlement"].(map[string]any)["sealer_role"] == RolePayee {
			f.sealWith(f.in.Legs[i].Label, payee)
		}
	}
	f.in.Policy = nil
	f.in.Candidates = []cosekey.Key{payee.key}
	result := Verify(f.in)
	assert.Empty(t, result.Failures)
	assert.Equal(t, PaymentAgreed, firstPayment(result))
}

func firstPayment(r Result) string {
	if len(r.Settlements) == 0 {
		return ""
	}
	return r.Settlements[0].PaymentState
}

func authenticated(r Result, record string) string {
	for _, l := range r.Legs {
		if l.Record == record {
			return l.AuthenticatedKey
		}
	}
	return ""
}

// assertLegKeys checks each leg's authenticated key is its sealer role's
// SHA-256 thumbprint, the form the key policy names.
func assertLegKeys(t *testing.T, f *fixture, result Result, payer, payee mldsaSigner) {
	t.Helper()
	require.Len(t, result.Legs, len(f.in.Legs))
	for i, leg := range f.in.Legs {
		want := payer.thumbOf
		if leg.Capsule["settlement"].(map[string]any)["sealer_role"] == RolePayee {
			want = payee.thumbOf
		}
		assert.Equal(t, want, result.Legs[i].AuthenticatedKey, leg.Label)
	}
}
