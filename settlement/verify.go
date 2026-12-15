// Package settlement builds the settlement leg records the payee and the
// payer seal and reports the verifier's reading of a set of legs, both for
// draft-mih-agent-settlement-records-00.
//
// Verification and state derivation are agent-action-capsule's
// (go/settlement.Verify). This package maps capsule-cli's leg files onto that
// verifier's input and its capsule-ID-keyed result back onto the labels the
// caller gave, and adds which sources back each delivery state.
//
// It is public only so a plugin can build against it, with
// no compatibility promise before v1, until settlement verification moves to
// agent-action-capsule.
package settlement

import (
	"encoding/hex"
	"slices"
	"strings"

	"github.com/action-state-group/agent-action-capsule/go/cosekey"
	aacsettlement "github.com/action-state-group/agent-action-capsule/go/settlement"
)

// Version is the settlement member version the legs this package builds carry.
const Version = aacsettlement.Version

// The four legs (§4.2).
const (
	LegTerms         = "terms"
	LegPayerObserved = "payer_observed"
	LegPayeeObserved = "payee_observed"
	LegDelivered     = "delivered"
)

// The two sealer roles (§3).
const (
	RolePayer = "payer"
	RolePayee = "payee"
)

// Payment states (§9.2).
const (
	PaymentTermsOnly   = "terms_only"
	PaymentPayerStated = "payer_stated"
	PaymentPayeeStated = "payee_stated"
	PaymentAgreed      = "agreed"
	PaymentMismatch    = "mismatch"
	PaymentUnjoined    = "unjoined"
)

// Delivery states (§9.3).
const (
	DeliveryNone     = "none"
	DeliveryStated   = "stated"
	DeliveryMatched  = "matched"
	DeliveryMismatch = "mismatch"
)

// The three delivery evidence sources, each a distinct kind of claim.
const (
	EvidenceSellerHandoff       = "seller_handoff"
	EvidenceCarrierConfirmation = "carrier_confirmation"
	EvidenceBuyerReceipt        = "buyer_receipt"
)

// Leg is one leg record as presented to the verifier.
type Leg struct {
	// Label is the caller's name for the leg, echoed in every report.
	Label string
	// Capsule is the leg decoded with json.Number preserved, without the
	// local-only signature and key_id fields.
	Capsule map[string]any
	// Envelope is the leg's Producer Envelope; nil when it carries none.
	Envelope []byte
}

// Input is a set of leg records and what the verifier holds besides them.
type Input struct {
	Legs []Leg
	// Objects are wrapped objects' octets the verifier holds, keyed by their
	// SHA-256 in lowercase hex. A wrapped entry's own content is used too.
	Objects map[string][]byte
	// Candidates are the public COSE keys an ML-DSA leg's envelope can be
	// verified under: such a leg names its key only by thumbprint. A leg no
	// candidate covers is envelope_key_unresolved. They are verification
	// material only and change no key policy.
	Candidates []cosekey.Key
	// Policy maps a sealer role (payer, payee) to the hex keys the verifier
	// accepts for it: an Ed25519 public key, or an ML-DSA key's hex SHA-256
	// COSE Key Thumbprint (the form Result.Keys names it by; for an ML-DSA-87 key, its SHA-384 one too). Nil means no key policy: the
	// sealer_not_authorized_for_role check is not performed, and each leg's
	// authenticated key is still reported for the caller's own policy (§3).
	Policy map[string][]string
}

// Report is one failure or finding, naming the legs it is about.
type Report struct {
	Records []string `json:"records"`
	Code    string   `json:"code"`
}

// Settlement is the derived state of the legs that answer one terms leg.
type Settlement struct {
	Terms        string `json:"terms"`
	PaymentState string `json:"payment_state"`
	AgreedStatus string `json:"agreed_status,omitempty"`
	// TermsAmount is set with agreed only: "equal" or "differs", whether the
	// payer's amount equals the terms leg's (§9.2). Agreed is about the
	// payment between the sides; an agreed payment whose amount differs from
	// the terms is not an agreement on the terms, and a caller must not
	// present it as one.
	TermsAmount   string   `json:"terms_amount,omitempty"`
	Differs       []string `json:"differs,omitempty"`
	DeliveryState string   `json:"delivery_state"`
	// DeliveryEvidence names which of the three distinct sources back the
	// delivery state, in this order: seller_handoff (a sent leg: what the
	// payee says it handed over, a claim, never proof of receipt),
	// carrier_confirmation (a delivered leg wrapping a delivery.proof: an
	// external party's document, carried by digest and not verified here),
	// and buyer_receipt (a received leg: the counterparty confirms what it
	// received). A delivery backed by seller_handoff alone is the seller's
	// statement only.
	DeliveryEvidence []string `json:"delivery_evidence,omitempty"`
}

// LegKey is what the verifier established about one leg's identity.
type LegKey struct {
	Record           string `json:"record"`
	CapsuleID        string `json:"capsule_id,omitempty"`
	AuthenticatedKey string `json:"authenticated_key,omitempty"`
}

// Result is the verifier's whole answer for one Input.
type Result struct {
	// Conforming is false when any leg has a failure.
	Conforming  bool         `json:"conforming"`
	Failures    []Report     `json:"failures"`
	Findings    []Report     `json:"findings"`
	Settlements []Settlement `json:"settlements"`
	Legs        []LegKey     `json:"legs"`
	// KeyPolicy is "applied" or "not_applied".
	KeyPolicy string `json:"key_policy"`
}

// Verify runs agent-action-capsule's settlement verifier over the legs and
// reports its answer by the caller's labels.
func Verify(in Input) Result {
	capsules := make([]interface{}, 0, len(in.Legs))
	for _, l := range in.Legs {
		capsules = append(capsules, wireCapsule(l))
	}
	aac := aacsettlement.VerifyWithKeys(aacsettlement.Input{Capsules: capsules, WrappedObjects: in.Objects, KeyPolicy: in.Policy}, in.Candidates)
	views := make([]legView, len(in.Legs))
	for i, l := range in.Legs {
		views[i] = newLegView(l, capsules[i], in)
	}
	markUnresolved(views)

	result := Result{
		Conforming:  aac.Conforming,
		Failures:    reports(aac.Failures, views),
		Findings:    reports(aac.Findings, views),
		Settlements: []Settlement{},
		Legs:        make([]LegKey, 0, len(in.Legs)),
		KeyPolicy:   "not_applied",
	}
	if aac.KeyPolicyApplied {
		result.KeyPolicy = "applied"
	}
	for i, l := range in.Legs {
		entry := LegKey{Record: l.Label}
		// Only a leg that passes its own Capsule and envelope checks has an
		// identity: another leg with the same capsule_id and key never lends
		// it one.
		if views[i].authenticated {
			entry.CapsuleID, entry.AuthenticatedKey = *views[i].id, views[i].key
		}
		result.Legs = append(result.Legs, entry)
	}
	// The verifier derives one settlement per terms capsule_id; each terms
	// leg that took part is reported, in input order, as the legs were before.
	for i, v := range views {
		if !v.live() || v.leg() != LegTerms {
			continue
		}
		for _, s := range aac.Settlements {
			if s.Terms != *v.id {
				continue
			}
			out := Settlement{
				Terms:         in.Legs[i].Label,
				PaymentState:  PaymentUnjoined,
				AgreedStatus:  s.AgreedStatus,
				TermsAmount:   s.TermsAmount,
				Differs:       s.Differs,
				DeliveryState: s.DeliveryState,
			}
			// No state of the draft applies to a conflated pair that otherwise
			// matches (sealer_conflation is listed as a failure); capsule-cli
			// reports it as legs that cannot be joined, never as agreed.
			if s.PaymentState != nil {
				out.PaymentState = *s.PaymentState
			}
			if s.DeliveryState != DeliveryNone {
				out.DeliveryEvidence = deliveryEvidence(s.Terms, views)
			}
			result.Settlements = append(result.Settlements, out)
		}
	}
	return result
}

// wireCapsule is the leg as the verifier reads it: the Capsule carrying its
// Producer Envelope as signature (hex). The verifier authenticates the
// envelope itself and names the key it authenticates.
func wireCapsule(l Leg) interface{} {
	if l.Capsule == nil {
		return nil
	}
	out := make(map[string]any, len(l.Capsule)+1)
	for name, value := range l.Capsule {
		out[name] = value
	}
	delete(out, "signature")
	delete(out, "key_id")
	if l.Envelope != nil {
		out["signature"] = hex.EncodeToString(l.Envelope)
	}
	return out
}

// legView is one input leg as the mapping reads it: its label, its record id
// as the verifier names it (nil when capsule_id is not a string), and the
// codes the verifier reports for this leg on its own.
type legView struct {
	label string
	id    *string
	// key is the hex key its envelope authenticates as the verifier names
	// it (Result.Keys): the raw Ed25519 key, or an ML-DSA key's SHA-256 COSE
	// Key Thumbprint; "" when none.
	key string
	s   map[string]any
	// failures are its record-level failure codes and findings its
	// record-level finding codes, from verifying the leg alone: everything
	// that does not depend on another leg. terms_ref_unresolved, which a leg
	// alone always reports, is left out.
	failures, findings map[string]bool
	// authenticated is whether the leg alone passed the Capsule checks and
	// its envelope authenticated key over its capsule_id.
	authenticated bool
	// unresolved is whether the leg is a live non-terms leg whose terms_ref
	// names no live terms leg: terms_ref_unresolved is then its own code.
	// It is kept apart from failures, which decide whether the leg is live.
	unresolved bool
}

// newLegView verifies the leg alone, with the same wrapped objects and key
// policy, to learn which record-level codes are its own. The verifier names
// a record by capsule_id only, so this is what tells apart two legs that
// share one (a valid copy and a re-signed or broken copy).
func newLegView(l Leg, wire interface{}, in Input) legView {
	v := legView{label: l.Label, failures: map[string]bool{}, findings: map[string]bool{}}
	if id, isString := l.Capsule["capsule_id"].(string); isString {
		v.id = &id
	}
	v.s, _ = l.Capsule["settlement"].(map[string]any)
	alone := aacsettlement.VerifyWithKeys(aacsettlement.Input{Capsules: []interface{}{wire}, WrappedObjects: in.Objects, KeyPolicy: in.Policy}, in.Candidates)
	for _, f := range alone.Failures {
		if f.Code != "terms_ref_unresolved" {
			v.failures[f.Code] = true
		}
	}
	for _, f := range alone.Findings {
		v.findings[f.Code] = true
	}
	// The verifier keys an authenticated record by capsule_id and key; the
	// leg alone has at most one.
	if v.id != nil {
		for record, key := range alone.Keys {
			if strings.HasPrefix(record, *v.id+":") {
				v.key = key
			}
		}
	}
	v.authenticated = v.key != ""
	return v
}

// markUnresolved sets unresolved on each live non-terms leg whose terms_ref
// names no live terms leg, as the verifier decides terms_ref_unresolved.
func markUnresolved(views []legView) {
	terms := map[string]bool{}
	for _, v := range views {
		if v.live() && v.leg() == LegTerms {
			terms[*v.id] = true
		}
	}
	for i, v := range views {
		ref, _ := v.s["terms_ref"].(string)
		views[i].unresolved = v.live() && v.leg() != LegTerms && !terms[ref]
	}
}

// live is whether the leg took part in the derived states: it has no failure
// of its own.
func (v legView) live() bool { return v.id != nil && len(v.failures) == 0 }

func (v legView) leg() string { text, _ := v.s["leg"].(string); return text }

func (v legView) names(id *string) bool {
	return (id == nil && v.id == nil) || (id != nil && v.id != nil && *id == *v.id)
}

// reports maps the verifier's entries back to labels. A record-level code
// names only the legs with that capsule_id whose own codes include it, one
// leg per entry in input order (the verifier reports them in that order); a
// leg passed twice under one key is reported once by the verifier and keeps
// every label. Any other entry is about legs together: each record names its
// live legs, or every leg with that capsule_id when none is live.
func reports(entries []aacsettlement.Entry, views []legView) []Report {
	remaining := map[string]int{}
	for _, e := range entries {
		if len(e.Records) == 1 {
			remaining[entryKey(e)]++
		}
	}
	used := map[string]int{}
	out := make([]Report, 0, len(entries))
	for _, e := range entries {
		records := []string{}
		var own []legView
		if len(e.Records) == 1 {
			for _, v := range views {
				if v.names(e.Records[0]) && (v.failures[e.Code] || v.findings[e.Code] || (e.Code == "terms_ref_unresolved" && v.unresolved)) {
					own = append(own, v)
				}
			}
		}
		switch {
		case len(own) > 0:
			// The verifier reports a record once per capsule_id and key (a
			// copy under a key already seen is skipped, and an unauthenticated
			// record repeating a code is reported once): one group of legs
			// per entry, in order, and the last entry keeps any left over.
			key := entryKey(e)
			remaining[key]--
			groups := byRecord(own)
			at := min(used[key], len(groups)-1)
			used[key]++
			last := at + 1
			if remaining[key] == 0 {
				last = len(groups)
			}
			for _, group := range groups[at:last] {
				for _, v := range group {
					records = append(records, v.label)
				}
			}
		case e.Code == "sealer_conflation" && len(e.Records) == 2:
			records = conflated(e.Records[0], e.Records[1], views)
		default:
			for _, id := range e.Records {
				records = append(records, together(id, views)...)
			}
		}
		out = append(out, Report{Records: records, Code: e.Code})
	}
	return out
}

// byRecord groups legs by the record the verifier makes of them, in order
// of first appearance: legs authenticated under one key are one record, and
// unauthenticated legs are one group.
func byRecord(legs []legView) [][]legView {
	var groups [][]legView
	index := map[string]int{}
	for _, v := range legs {
		key := ""
		if v.authenticated {
			key = v.key
		}
		at, seen := index[key]
		if !seen {
			at = len(groups)
			index[key] = at
			groups = append(groups, nil)
		}
		groups[at] = append(groups[at], v)
	}
	return groups
}

func entryKey(e aacsettlement.Entry) string {
	if e.Records[0] == nil {
		return e.Code + "\x00"
	}
	return e.Code + "\x00:" + *e.Records[0]
}

// together is the labels a record of an entry about several legs names: its
// live legs, or every leg with that capsule_id when none is live.
func together(id *string, views []legView) []string {
	var live, all []string
	for _, v := range views {
		if v.names(id) {
			all = append(all, v.label)
			if v.live() {
				live = append(live, v.label)
			}
		}
	}
	if len(live) > 0 {
		return live
	}
	return all
}

// conflated is the labels of a sealer_conflation pair: the payer-observed
// legs with capsule_id payer and the payee-observed legs with capsule_id
// payee that share an authenticated key. Only legs that pass their own
// Capsule and envelope checks take part.
func conflated(payer, payee *string, views []legView) []string {
	var payers, payees []string
	for _, p := range views {
		if !p.names(payer) || !p.authenticated || p.leg() != LegPayerObserved {
			continue
		}
		for _, q := range views {
			if q.names(payee) && q.authenticated && q.key == p.key && q.leg() == LegPayeeObserved {
				if !slices.Contains(payers, p.label) {
					payers = append(payers, p.label)
				}
				if !slices.Contains(payees, q.label) {
					payees = append(payees, q.label)
				}
			}
		}
	}
	if len(payers) == 0 {
		return append(together(payer, views), together(payee, views)...)
	}
	return append(payers, payees...)
}

// deliveryEvidence names the sources behind a delivery state from the
// delivered legs that answer the terms leg termsID and took part in it. The
// verifier derives the state; which sources back it is capsule-cli's reading.
func deliveryEvidence(termsID string, views []legView) []string {
	sources := map[string]bool{}
	for _, v := range views {
		if !v.live() || v.leg() != LegDelivered || v.s["terms_ref"] != termsID {
			continue
		}
		d, _ := v.s["delivery"].(map[string]any)
		switch d["direction"] {
		case "sent":
			sources[EvidenceSellerHandoff] = true
		case "received":
			sources[EvidenceBuyerReceipt] = true
		}
		entries, _ := v.s["wrapped"].([]any)
		for _, item := range entries {
			if w, _ := item.(map[string]any); w["type"] == "delivery.proof" {
				sources[EvidenceCarrierConfirmation] = true
			}
		}
	}
	var evidence []string
	for _, source := range []string{EvidenceSellerHandoff, EvidenceCarrierConfirmation, EvidenceBuyerReceipt} {
		if sources[source] {
			evidence = append(evidence, source)
		}
	}
	return evidence
}
