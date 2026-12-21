package resultplugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"os"
	"sort"
	"time"

	"github.com/action-state-group/agent-action-capsule/go/canonical"
	"github.com/action-state-group/agent-action-capsule/go/evidenceresult"
	emit "github.com/action-state-group/capsule-evidence/go"
	"github.com/action-state-group/capsule-evidence/go/artifact"
	"github.com/action-state-group/checkpointed-local-log/go/cll"
	"github.com/spf13/cobra"
)

// `result build` seals a caller-supplied Evidence Result v0 into the
// profile's log as one Capsule whose payload is the Result, the root a
// bundle and its page are built on (capsule-cli#324). The Result's document
// gate is agent-action-capsule's evidenceresult (capsule-cli#473): its
// schema and its cross-element rules, the same gate the Python reference
// runs. What this file adds is capsule-cli's own: the input size limit, the
// --contract match, that every record the Result cites is in the profile's
// log and its artifact store, so a bundle rooted on it carries them, and the
// seal. The book plugin's `book result build` and the deal plugin's
// `deal terms-result` call CheckResult too, then add what only their stores
// can check.

const (
	// resultActionID and resultDeveloper name the Capsule `result build`
	// seals; its operator is the profile's.
	resultActionID  = "evidence-result"
	resultDeveloper = "capsulectl"
)

// DecodeResult reads one Result document as evidenceresult.Decode does (one
// JSON object, numbers kept as json.Number, invalid UTF-8, unpaired
// surrogate escapes and trailing data refused), after the input size limit
// every capsule-cli input has. A refusal is an input error.
func DecodeResult(raw []byte) (map[string]interface{}, error) {
	if len(raw) > cli.MaxInput {
		return nil, cli.InputError("the input exceeds the 12 MiB size limit")
	}
	doc, err := evidenceresult.Decode(raw)
	if err != nil {
		// The parser's text can quote bytes of the file, which the file's
		// author chose, so the failure names the rule only (capsule-cli#893).
		return nil, cli.InputError("Result v0 document must be one JSON object, valid UTF-8, with no trailing data")
	}
	return doc, nil
}

// CheckedResult is what the gate establishes about a Result: the contracts
// its claims name and its claims as evidenceresult reads them. ContractRef
// is the contract --contract named, or the one contract every claim names;
// a Result whose claims span contracts (a requirement claim beside a close
// claim, as the upstream vectors do) has none.
type CheckedResult struct {
	Contracts   []string
	ContractRef string
	Claims      []evidenceresult.Claim
}

// CheckResult is the whole document gate: evidenceresult.CheckRecords over
// doc and the records a bundle rooted on it would carry, each keyed by the
// digest the Result cites it by (a Capsule ID) with its disclosed payload
// or marked withheld, then the --contract match, when contract is given.
// The caller resolves each record's identity and disclosure; the gate reads
// records only for a close or calibration claim. A refusal is an input error
// whose text names the failing check and counts its findings, in fixed
// wording: a finding quotes the document (member names, claim ids, values),
// which its author chose, and a failure object an agent reads carries no
// such text (R2, capsule-evidence#1038, capsule-cli#893). The findings stay
// in evidenceresult.Error for a caller that reads them as data.
func CheckResult(doc map[string]interface{}, contract string, records []evidenceresult.Record) (CheckedResult, error) {
	claims, err := evidenceresult.CheckRecords(doc, records)
	var refused *evidenceresult.Error
	if errors.As(err, &refused) {
		return CheckedResult{}, cli.Hint(cli.ErrInput, refusalText(refused))
	}
	if err != nil {
		return CheckedResult{}, err
	}
	result := CheckedResult{Claims: claims, ContractRef: contract}
	contracts := make(map[string]bool)
	mismatched := 0
	for _, claim := range claims {
		contracts[claim.ContractRef] = true
		if contract != "" && claim.ContractRef != contract {
			mismatched++
		}
	}
	for name := range contracts {
		result.Contracts = append(result.Contracts, name)
	}
	sort.Strings(result.Contracts)
	if contract == "" && len(result.Contracts) == 1 {
		result.ContractRef = result.Contracts[0]
	}
	if mismatched > 0 {
		return CheckedResult{}, cli.Hint(cli.ErrInput, fmt.Sprintf("the Result does not match --contract: %d claim(s) name another contract", mismatched))
	}
	return result, nil
}

// refusalText is the fixed wording for a gate refusal: the check that failed
// and how many findings it made, never a finding's text.
func refusalText(refused *evidenceresult.Error) string {
	if refused.Schema {
		return fmt.Sprintf("the Result does not satisfy %s: %d schema finding(s)", evidenceresult.Version, len(refused.Findings))
	}
	return fmt.Sprintf("the Result does not cross-check: %d finding(s)", len(refused.Findings))
}

// needsRecords reports whether doc carries a close or calibration claim,
// the two whose rules read the records they cite.
func needsRecords(doc map[string]interface{}) bool {
	claims, _ := doc["claims"].([]interface{})
	for _, raw := range claims {
		claim, _ := raw.(map[string]interface{})
		if t := claim["type"]; t == evidenceresult.TypeClose || t == evidenceresult.TypeCalibration {
			return true
		}
	}
	return false
}

// logRecords is every Capsule in t's log as a disclosing bundle over it
// carries it: AssembleBundle carries every record in the log, with the
// disclosures its own disclosures step reads, so this reuses that step and
// its policy (an original bound to the Capsule's payload digest, never one
// matched by name; a disclosure capsule's input withheld). Each record is
// keyed by its Capsule ID with its disclosed agent_input, or withheld. A
// Close's state is read from the links of every record, cited or not, so
// none is left out (section 4.1). An entry the store does not hold is
// refused, as a bundle over the log refuses it.
// scanPage is the CLL page size logRecords reads with; tests lower it to
// force many scans.
var scanPage = cll.MaxScanLimit

func logRecords(ctx context.Context, t *cli.Target) ([]evidenceresult.Record, error) {
	var leaves [][]byte
	for after := uint64(0); ; {
		page, err := t.Log.ScanEntries(ctx, after, scanPage)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		for _, entry := range page {
			after, leaves = entry.Seq, append(leaves, entry.Value)
		}
	}
	_, cose, err := cli.ProfileTrust(t.Profile)
	if err != nil {
		return nil, err
	}
	_, overlay, err := cli.Disclosures(ctx, t.Artifacts, leaves, "selected", cli.BundleOptions{CandidateKeys: cose})
	if err != nil {
		return nil, err
	}
	records := make([]evidenceresult.Record, len(leaves))
	for i, leaf := range leaves {
		id := hex.EncodeToString(leaf)
		payload, disclosed := overlay[id]["agent_input"]
		records[i] = evidenceresult.Record{Digest: id, Payload: payload, Withheld: !disclosed}
	}
	return records, nil
}

// ResultStatement is the document in its canonical (JCS) form, the bytes
// `--out` writes and a seal commits to, and the SHA-256 of those bytes.
func ResultStatement(doc map[string]interface{}) ([]byte, string, error) {
	encoded, err := canonical.JCS(doc)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(encoded)
	return encoded, hex.EncodeToString(sum[:]), nil
}

// WriteOutput writes data at path as a new file, or leaves alone a regular
// file already holding exactly these bytes, so a repeat of a verb with the
// same output flags is the no-op it reports. Anything else at the path is
// refused by name and nothing is overwritten. sealed says what was sealed
// regardless and where its id is ("the record is sealed: see record_id"),
// so the caller passes another path, or moves the file, and repeats.
func WriteOutput(flag, path string, data []byte, sealed string) error {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := cli.AtomicFile(path, data, false); errors.Is(err, os.ErrExist) {
			return cli.Hint(cli.ErrInput, fmt.Sprintf("%s %s was created by another process while this one ran; nothing was overwritten (%s); repeat to compare it, or pass another path", flag, path, sealed))
		} else if err != nil {
			return err
		}
		return nil
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return cli.Hint(cli.ErrInput, fmt.Sprintf("%s %s exists and is not a regular file; nothing was written there (%s); pass another path", flag, path, sealed))
	}
	existing, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(existing, data) {
		return cli.Hint(cli.ErrInput, fmt.Sprintf("%s %s already exists and does not hold these bytes; nothing was overwritten (%s); pass another path, or move that file, and repeat", flag, path, sealed))
	}
	return nil
}

// resultBuildResult is what `result build` reports.
type resultBuildResult struct {
	CapsuleID       string   `json:"capsule_id"`
	Seq             uint64   `json:"seq"`
	AlreadyBuilt    bool     `json:"already_built"`
	ContractRef     string   `json:"contract_ref,omitempty"`
	ContractRefs    []string `json:"contract_refs"`
	Claims          int      `json:"claims"`
	Cites           []string `json:"cites"`
	StatementDigest string   `json:"statement_digest"`
	Result          string   `json:"result,omitempty"`
	Capsule         string   `json:"capsule,omitempty"`
}

// claimCites is every digest a claim cites, in the order it cites them:
// evidence, a disclosure carrier's evidence, then close.close_ref and
// close.peer_close_ref (which the gate already holds to be in evidence).
// subject_bundle is not a citation (spec section 4.5): a Result is sealed
// without that Bundle.
func claimCites(claim evidenceresult.Claim) []string {
	cited := append(append([]string(nil), claim.Evidence...), claim.CarrierEvidence...)
	if claim.Close != nil {
		for _, ref := range []string{claim.Close.Ref, claim.Close.PeerRef} {
			if ref != "" {
				cited = append(cited, ref)
			}
		}
	}
	return cited
}

// resultCites is every record the Result cites, each once, in citation
// order: the Capsule's acted_on references.
func resultCites(checked CheckedResult) []string {
	cites := []string{}
	seen := make(map[string]bool)
	for _, claim := range checked.Claims {
		for _, digest := range claimCites(claim) {
			if !seen[digest] {
				seen[digest] = true
				cites = append(cites, digest)
			}
		}
	}
	return cites
}

// resultRequest is the Capsule `result build` seals: an fyi whose payload
// is the canonical Result and whose references cite, acted_on, every record
// the Result cites, so a bundle's closure from it carries them. Its time is
// the Result's generated_at, so the same document under the same key seals
// the same Capsule. digest_alg is "SHA-256", the spelling a bundle's
// closure follows (citedIDs; aac bundle.go): any other spelling would seal
// references no bundle walks.
func resultRequest(p cli.Profile, doc map[string]interface{}, encoded []byte, cites []string) (cli.Request, error) {
	at, _ := doc["generated_at"].(string)
	generated, err := time.Parse(time.RFC3339, at)
	if err != nil {
		// time.Parse quotes the value the file chose, so the text is fixed.
		return cli.Request{}, cli.InputError("generated_at must be an RFC 3339 date-time")
	}
	references := make([]emit.Reference, 0, len(cites))
	for _, digest := range cites {
		references = append(references, emit.Reference{Type: "agent-action-capsule", DigestAlg: "SHA-256", Digest: digest, CitationPurpose: "acted_on"})
	}
	return cli.Request{
		Version: "capsule-seal-request/v1",
		Capsule: emit.Input{ActionID: resultActionID, ActionType: emit.ActionTypeFYI, Operator: p.Operator, Developer: resultDeveloper, Timestamp: generated.UTC().Truncate(time.Second), References: references},
		Payload: json.RawMessage(encoded),
	}, nil
}

// inLog reports whether the log holds a record with this Capsule ID.
func inLog(c *cobra.Command, log cll.Backend, capsuleID string) (cll.Entry, bool, error) {
	id, err := hex.DecodeString(capsuleID)
	if err != nil || len(id) != cll.EntryBytes {
		return cll.Entry{}, false, nil
	}
	entry, err := log.GetEntry(c.Context(), id)
	if errors.Is(err, cll.ErrNotFound) {
		return cll.Entry{}, false, nil
	}
	return entry, err == nil, err
}

const resultBuildLong = `Seal a caller-supplied Evidence Result v0 into the profile's log as one
Capsule whose payload is the Result, after checking it. Nothing is sealed when
a check fails.

Checked: agent-action-capsule's Evidence Result v0 gate (its schema, under
which every claim cites at least one record, and its cross-element rules:
unique claim ids, buckets, coverage counts, revisions, requirements_covered,
coverage_report, and each close and calibration claim against every record
in the log (below)); the claims name --contract, when given; every record a
claim cites is in the profile's log and its artifact store; the document has
a canonical (JCS) form, so counts are integers (7, not 7.0); generated_at is
an RFC 3339 date-time, since it is the Capsule's time.

A close or calibration claim is checked against the records a bundle over
this log carries: every Capsule in the log, read by its Capsule ID, with the
payload original (agent_input) the artifact store holds for it, or as
withheld when it holds none. So a calibration claim needs its summary's original retained, and
a Close's state is read from the links of every record in the log.

The Capsule cites every record the Result cites (acted_on), so a bundle rooted
on it carries them. Next: cll checkpoint create, then disclose --root with the
capsule_id, then presentation build --bundle for the Result page. disclose
carries the cited records' originals, so they must still be retained.

On a book profile this is book result build, which seals into the book.

A repeat with the same document and key returns the Capsule already in the
log. --out and --capsule-out are left alone when they already hold the same
bytes, and refused when they hold anything else; the Result is still sealed
and its Capsule reported.`

func resultBuildCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "build", Short: "Seal a checked Evidence Result v0 into the profile's log as the Capsule a Result page is built on", Long: resultBuildLong, Args: cli.NoArgs, RunE: func(c *cobra.Command, _ []string) (err error) {
		p, e := cli.Selected(c)
		if e != nil {
			return e
		}
		if done, e := cli.DelegateLog(c, p, nil); done {
			return e
		}
		if p.ReadOnly {
			return cli.ErrReadOnlyCLL
		}
		resultPath, _ := c.Flags().GetString("result")
		contract, _ := c.Flags().GetString("contract")
		out, _ := c.Flags().GetString("out")
		capsuleOut, _ := c.Flags().GetString("capsule-out")
		if resultPath == "" {
			return cli.InputError("--result is required")
		}
		raw, e := cli.ReadInput(resultPath)
		if e != nil {
			return e
		}
		doc, e := DecodeResult(raw)
		if e != nil {
			return e
		}
		t, e := cli.OpenTarget(c.Context(), p, cli.UsePublication)
		if e != nil {
			return e
		}
		defer func() { err = errors.Join(err, t.Close()) }()
		var records []evidenceresult.Record
		if needsRecords(doc) {
			if records, e = logRecords(c.Context(), t); e != nil {
				return e
			}
		}
		checked, e := CheckResult(doc, contract, records)
		if e != nil {
			return e
		}
		encoded, digest, e := ResultStatement(doc)
		if e != nil {
			return cli.Hint(cli.ErrInput, "the Result cannot be put in canonical (JCS) form: "+e.Error())
		}
		cites := resultCites(checked)
		request, e := resultRequest(p, doc, encoded, cites)
		if e != nil {
			return e
		}
		private, e := cli.PrivateKey(p.Signing)
		if e != nil {
			return e
		}
		if e = cli.RequirePublisherKey(p, private); e != nil {
			return e
		}
		record, e := cli.Seal(request, private)
		if e != nil {
			return e
		}
		// Every cited record must be in the log and its Capsule in the
		// artifact store, both of which a bundle built on this one reads.
		for _, digest := range cites {
			_, ok, e := inLog(c, t.Log, digest)
			if e != nil {
				return e
			}
			if ok {
				if _, e = t.Artifacts.Get(c.Context(), digest); errors.Is(e, artifact.ErrNotFound) {
					return cli.Hint(cli.ErrInput, fmt.Sprintf("the Result cites %s, which this profile's log lists but whose Capsule its artifact store does not hold; a bundle could not carry it", digest))
				} else if e != nil {
					return e
				}
				continue
			}
			return cli.Hint(cli.ErrInput, fmt.Sprintf("the Result cites %s, which is not a record in this profile's log; a Result is sealed only over records its bundle can carry (publish them here first)", digest))
		}
		result := resultBuildResult{ContractRef: checked.ContractRef, ContractRefs: checked.Contracts, Claims: len(checked.Claims), Cites: cites, StatementDigest: digest, CapsuleID: record.CapsuleID}
		entry, already, e := inLog(c, t.Log, record.CapsuleID)
		if e != nil {
			return e
		}
		if already {
			result.AlreadyBuilt, result.Seq = true, entry.Seq
		} else {
			published, e := t.Publish(c.Context(), request, private)
			if published.CapsuleID == "" {
				return e
			}
			result.Seq = published.Sequence
			if e != nil {
				return errors.Join(e, cli.Output(c, result))
			}
		}
		// The Capsule is in the log from here on: a failure writing either
		// file still reports its capsule_id, so the caller never loses it.
		const sealed = "the Result is sealed: see capsule_id"
		if out != "" {
			if e = WriteOutput("--out", out, encoded, sealed); e != nil {
				return errors.Join(e, cli.Output(c, result))
			}
			result.Result = out
		}
		if capsuleOut != "" {
			// The record as `seal --output` writes it: prepared, so
			// `verify --capsule` reads it.
			prepared, e := artifact.Prepare(record)
			var stored []byte
			if e == nil {
				stored, e = json.Marshal(prepared)
			}
			if e == nil {
				e = WriteOutput("--capsule-out", capsuleOut, stored, sealed)
			}
			if e != nil {
				return errors.Join(e, cli.Output(c, result))
			}
			result.Capsule = capsuleOut
		}
		return cli.Output(c, result)
	}}
	cmd.Flags().String("result", "", "Evidence Result v0 document to seal (JSON)")
	cmd.Flags().String("contract", "", "The <contract_id>@<version> every claim must name; default: the one contract the claims name, if they name one")
	cmd.Flags().String("out", "", "Also write the Result in its canonical (JCS) form, the bytes the Capsule's payload digest covers (required on a profile whose log a plugin keeps)")
	cmd.Flags().String("capsule-out", "", "Also write the sealed Capsule as an artifact.Record for `verify --capsule`")
	return cmd
}

// resultCommand is `capsulectl result`: `build` is the core's.
func resultCommand() *cobra.Command {
	group := &cobra.Command{Use: "result", Short: "Seal an Evidence Result v0 as the root of a Result page"}
	group.AddCommand(resultBuildCommand())
	return group
}
