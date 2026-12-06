package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	emit "github.com/action-state-group/capsule-emit/go"
	"github.com/action-state-group/capsule-emit/go/artifact"
	"github.com/action-state-group/checkpointed-local-log/go/cll"
	"github.com/spf13/cobra"
)

// The check-plugin contract (docs/CHECK-PLUGIN.md): before a governed action,
// capsulectl runs the profile's pinned check plugin on one JSON input, reads
// one JSON answer, seals that answer as a capsule and only then lets the
// action run. The plugin is the executable the profile's rules_checker pin
// names (command, SHA-256, timeout) with protocol "check-plugin/v0"; a pin
// without it is the older rules checker and is left alone. The core knows no
// plugin: any conforming executable answers the same way.
const (
	CheckProtocol     = "check-plugin/v0"
	CheckInputSchema  = "check-plugin-input/v0"
	CheckResultSchema = "check-plugin-result/v0"

	checkAnswerKind = "check-answer/v0"
	checkRecordKind = "check-action-record/v0"
	checkHumanKind  = "check-human-answer/v0"
	// checkReleasePrefix starts the signed action_id of an action record that
	// ran on a person's answer; the answer's capsule id follows it.
	checkReleasePrefix = "check-release:"
	checkClaimKind     = "check-claim/v0"
	checkNoneConfig    = "none_configured"
	checkMaxOutput     = RulesMaxOutput
	checkMaxContext    = 64 << 10
	DecisionAllow      = "allow"
	DecisionRefuse     = "refuse"
	DecisionAskHuman   = "ask_human"
)

// ErrRefused is a governed action the check did not let run: refused, or a
// configured check that could not answer. Nothing ran; the answer is sealed.
var ErrRefused = errors.New("refused: the check did not allow this action")

type CheckAction struct {
	Name          string          `json:"name"`
	PayloadDigest string          `json:"payload_digest"`
	ArgvDigest    string          `json:"argv_digest"`
	Payload       json.RawMessage `json:"payload,omitempty"`
}

type CheckIdentity struct {
	Operator  string `json:"operator"`
	Developer string `json:"developer"`
}

// CheckInput is what the plugin reads on stdin. The payload itself is sent
// only when the pin opts in (send_payload): by default the plugin sees the
// digest alone.
type CheckInput struct {
	Schema   string          `json:"schema"`
	Action   CheckAction     `json:"action"`
	Identity CheckIdentity   `json:"identity"`
	Context  json.RawMessage `json:"context,omitempty"`
}

type CheckReason struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

type CheckPluginID struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// CheckAnswer is the one answer a conforming plugin prints on stdout.
type CheckAnswer struct {
	Schema   string        `json:"schema"`
	Decision string        `json:"decision"`
	Reasons  []CheckReason `json:"reasons"`
	Plugin   CheckPluginID `json:"plugin"`
}

// ParseCheckAnswer reads a plugin's answer strictly: exactly one JSON
// object of the contract's members, one of the three decisions, reasons when
// the answer is not allow, and the plugin's name and version.
func ParseCheckAnswer(raw []byte) (CheckAnswer, error) {
	var r CheckAnswer
	if err := DecodeJSONAs("the check plugin's answer", raw, &r); err != nil {
		return r, err
	}
	// Member names are exact (encoding/json would match "Decision" to
	// decision) and reasons is required as an array, null or absent
	// included. The bytes must also be sealable: a duplicate member would
	// pass the struct decode and fail when the answer is bound.
	if err := checkNoDuplicateMembers(json.NewDecoder(bytes.NewReader(raw))); err != nil {
		return r, err
	}
	if err := checkExactMembers(raw); err != nil {
		return r, err
	}
	if _, err := emit.DigestJSON(json.RawMessage(raw)); err != nil {
		return r, errors.New("the answer cannot be sealed as JSON: " + err.Error())
	}
	switch {
	case r.Schema != CheckResultSchema:
		return r, fmt.Errorf("schema must be %s", CheckResultSchema)
	case !slices.Contains([]string{DecisionAllow, DecisionRefuse, DecisionAskHuman}, r.Decision):
		return r, errors.New("decision must be allow, refuse or ask_human")
	case r.Decision != DecisionAllow && len(r.Reasons) == 0:
		return r, errors.New("a refuse or ask_human answer needs at least one reason")
	case r.Plugin.Name == "" || r.Plugin.Version == "":
		return r, errors.New("plugin.name and plugin.version are required")
	}
	for _, reason := range r.Reasons {
		if reason.Code == "" || reason.Text == "" {
			return r, errors.New("every reason needs a code and a text")
		}
	}
	return r, nil
}

// checkNoDuplicateMembers walks one JSON value and refuses an object that
// repeats a member name, which a struct decode would silently merge.
func checkNoDuplicateMembers(d *json.Decoder) error {
	tok, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name, _ := key.(string)
			if seen[name] {
				return errors.New("the answer repeats the member " + name)
			}
			seen[name] = true
			if err := checkNoDuplicateMembers(d); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err := checkNoDuplicateMembers(d); err != nil {
				return err
			}
		}
	}
	_, err = d.Token()
	return err
}

// checkExactMembers holds the answer's members to the contract's exact
// names and shapes, at every level.
func checkExactMembers(raw []byte) error {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return errors.New("the answer is not a JSON object")
	}
	keys := func(m map[string]json.RawMessage, want ...string) bool {
		if len(m) != len(want) {
			return false
		}
		for _, k := range want {
			if _, ok := m[k]; !ok {
				return false
			}
		}
		return true
	}
	if !keys(top, "schema", "decision", "reasons", "plugin") {
		return errors.New("the answer's members must be exactly schema, decision, reasons and plugin")
	}
	if !bytes.HasPrefix(bytes.TrimSpace(top["reasons"]), []byte("[")) {
		return errors.New("reasons is required and must be an array")
	}
	var reasons []map[string]json.RawMessage
	if err := json.Unmarshal(top["reasons"], &reasons); err != nil {
		return errors.New("reasons must be an array of objects")
	}
	for _, reason := range reasons {
		if !keys(reason, "code", "text") {
			return errors.New("each reason's members must be exactly code and text")
		}
	}
	var plugin map[string]json.RawMessage
	if err := json.Unmarshal(top["plugin"], &plugin); err != nil || !keys(plugin, "name", "version") {
		return errors.New("plugin's members must be exactly name and version")
	}
	return nil
}

// Failure classes of a configured plugin that could not answer. Each is a
// refuse: the action does not run.
const (
	checkUnavailable   = "unavailable"
	checkTimeout       = "timeout"
	checkCrashed       = "crashed"
	checkMalformed     = "malformed"
	checkNonconforming = "nonconforming"
)

// checkOutcome is what running the plugin came to: the effective decision
// (never allow on a failure), the failure class, and the plugin's answer and
// raw output when it gave one.
type checkOutcome struct {
	Decision  string
	Failure   string
	Detail    string
	Result    *CheckAnswer
	RawSHA256 string
	Raw       []byte
	Truncated bool
}

// capWriter keeps at most n bytes and records that more arrived, so a plugin
// cannot grow the core's memory.
type capWriter struct {
	buf      bytes.Buffer
	n        int
	overflow bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	total := len(p)
	if room := w.n - w.buf.Len(); len(p) > room {
		w.overflow = true
		p = p[:max(room, 0)]
	}
	w.buf.Write(p)
	return total, nil
}

// checkExecutableCopy reads the pinned executable once from its checked
// trusted path, hashes those bytes against the pin and writes them to a
// private directory: the copy runs, so what runs is what was hashed.
func checkExecutableCopy(pin ProfileRulesChecker) (path string, cleanup func(), err error) {
	cleanup = func() {}
	if len(pin.Command) == 0 {
		return "", cleanup, errors.New("no check plugin is pinned")
	}
	checked, err := CheckedTrustedPath(pin.Command[0])
	if err != nil {
		return "", cleanup, err
	}
	f, err := os.Open(checked)
	if err != nil {
		return "", cleanup, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, RulesMaxExecutable+1))
	if err != nil {
		return "", cleanup, err
	}
	if len(raw) > RulesMaxExecutable {
		return "", cleanup, errors.New("the pinned check plugin is too large")
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != pin.SHA256 {
		return "", cleanup, errors.New("the check plugin changed since it was pinned")
	}
	dir, err := os.MkdirTemp("", "capsulectl-check-")
	if err != nil {
		return "", cleanup, err
	}
	cleanup = func() { os.RemoveAll(dir) }
	path = filepath.Join(dir, "plugin")
	if err = os.WriteFile(path, raw, 0o700); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return path, cleanup, nil
}

// runCheckPlugin runs the pinned plugin on input and classifies what came
// back. It never errors: a plugin that could not answer is an outcome whose
// decision is refuse.
func runCheckPlugin(ctx context.Context, pin ProfileRulesChecker, input []byte) checkOutcome {
	fail := func(class, detail string) checkOutcome {
		return checkOutcome{Decision: DecisionRefuse, Failure: class, Detail: detail}
	}
	timeout, err := RulesTimeout(pin.Timeout)
	if err != nil {
		return fail(checkUnavailable, SafeError(err))
	}
	copied, cleanup, err := checkExecutableCopy(pin)
	defer cleanup()
	if err != nil {
		return fail(checkUnavailable, SafeError(err))
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, copied, pin.Command[1:]...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	cmd.Stdin = bytes.NewReader(input)
	stdout, stderr := &capWriter{n: checkMaxOutput}, &capWriter{n: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	KillGroupOnCancel(cmd)
	cmd.WaitDelay = time.Second
	runErr := cmd.Run()
	raw := stdout.buf.Bytes()
	sum := sha256.Sum256(raw)
	withRaw := func(o checkOutcome) checkOutcome {
		o.Raw, o.RawSHA256, o.Truncated = raw, hex.EncodeToString(sum[:]), stdout.overflow
		return o
	}
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return withRaw(fail(checkTimeout, "the check plugin did not answer within "+timeout.String()))
	case runErr != nil:
		why := strings.TrimSpace(stderr.buf.String())
		if why == "" {
			why = runErr.Error()
		}
		return withRaw(fail(checkCrashed, "the check plugin failed: "+firstLine(why)))
	case stdout.overflow:
		return withRaw(fail(checkNonconforming, fmt.Sprintf("the check plugin's answer is over %d bytes", checkMaxOutput)))
	case !json.Valid(raw):
		return withRaw(fail(checkMalformed, "the check plugin's answer is not one JSON value"))
	}
	result, err := ParseCheckAnswer(raw)
	if err != nil {
		return withRaw(fail(checkNonconforming, SafeError(err)))
	}
	return withRaw(checkOutcome{Decision: result.Decision, Result: &result})
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	if len(line) > 200 {
		line = line[:200]
	}
	return line
}

func checkSHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// checkActionDigest binds an approval to the action as run: its name, its
// payload digest, the exact argv, the program it resolves to, the working
// directory and the context it was checked with. The plugin judges the
// declared action; the core does not sandbox what the command then does.
func checkActionDigest(name, payloadDigest string, argv []string, program, cwd string, context []byte) string {
	b, _ := json.Marshal(struct {
		Name          string   `json:"name"`
		PayloadDigest string   `json:"payload_digest"`
		Argv          []string `json:"argv"`
		Program       string   `json:"program"`
		Cwd           string   `json:"cwd"`
		ContextDigest string   `json:"context_digest"`
	}{name, payloadDigest, argv, program, cwd, checkSHA256Hex(context)})
	return checkSHA256Hex(b)
}

// checkSealer seals the check's capsules with the profile's key through the
// target's own publish path, so each is a record of the profile's log.
type checkSealer struct {
	t         *Target
	key       ed25519.PrivateKey
	operator  string
	developer string
}

func (s checkSealer) request(kind, digest string, payload map[string]any, idPrefix ...string) (Request, error) {
	payload["kind"] = kind
	body, err := json.Marshal(payload)
	if err != nil {
		return Request{}, err
	}
	now := time.Now().UTC()
	prefix := kind
	if len(idPrefix) > 0 {
		prefix = idPrefix[0]
	}
	return Request{
		Version: "capsule-seal-request/v1",
		Capsule: emit.Input{
			ActionID:   fmt.Sprintf("%s:%s:%d", prefix, digest[:16], now.UnixNano()),
			ActionType: emit.ActionTypeFYI,
			Operator:   s.operator,
			Developer:  s.developer,
			Timestamp:  now,
		},
		Payload: body,
	}, nil
}

func (s checkSealer) publish(ctx context.Context, r Request) (Publication, error) {
	return s.t.Publish(ctx, r, s.key)
}

// checkPayloadOf reads the JSON payload original a sealed record carries.
// It trusts nothing: use verifiedPayload for a record whose signer matters.
func checkPayloadOf(r artifact.Record) (map[string]any, error) {
	for _, a := range r.Artifacts {
		if a.Name == "payload" && a.State == artifact.Present {
			var m map[string]any
			if err := json.Unmarshal(a.Content, &m); err != nil {
				return nil, err
			}
			return m, nil
		}
	}
	return nil, errors.New("the capsule carries no payload original")
}

// verifiedPayload verifies the record against the trusted keys and returns
// its payload only when that payload is the original the signed capsule
// commits to, so an unbound attachment named payload never passes for it.
func verifiedPayload(r artifact.Record, trusted []ed25519.PublicKey) (map[string]any, error) {
	checks, err := artifact.Verify(r, trusted)
	if err != nil {
		return nil, err
	}
	v, ok := checks["payload"]
	if !ok || !v.Bound || !v.Verified || v.State != artifact.Present {
		return nil, errors.New("the capsule's payload is not bound to its signed digest")
	}
	for _, a := range r.Artifacts {
		if a.Name == "payload" && a.Binding != artifact.PayloadDigest {
			return nil, errors.New("the attachment named payload is not bound to the capsule's payload_digest")
		}
	}
	return checkPayloadOf(r)
}

// checkScanLog calls fn with the payload of every record of the profile's
// own log that carries one. Any read error stops the scan with that error,
// so a caller that decides on "not found" fails closed on a record it could
// not read.
func checkScanLog(ctx context.Context, t *Target, fn func(id string, rec artifact.Record, payload map[string]any) bool) error {
	var after uint64
	for {
		entries, err := t.Log.ScanEntries(ctx, after, 500)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return nil
		}
		for _, e := range entries {
			after = e.Seq
			id := hex.EncodeToString(e.Value)
			rec, err := t.Artifacts.Get(ctx, id)
			if errors.Is(err, artifact.ErrNotFound) {
				continue // an id appended by `cll append` whose capsule this store does not hold
			}
			if err != nil {
				return fmt.Errorf("read log entry %d: %w", e.Seq, err)
			}
			m, err := checkPayloadOf(rec)
			if err != nil {
				m = nil // purged or absent payload: fn may still read the signed capsule
			}
			if fn(id, rec, m) {
				return nil
			}
		}
	}
}

// checkAnswerHeldInLog is whether the ask_human answer is an entry of this
// profile's own log, not merely a record in a shared artifact store.
func checkAnswerHeldInLog(ctx context.Context, t *Target, answerID string) (bool, error) {
	var held bool
	err := checkScanLog(ctx, t, func(id string, _ artifact.Record, _ map[string]any) bool {
		held = id == answerID
		return held
	})
	return held, err
}

// checkAnswerReleased is whether an earlier action record already ran on a
// person's answer to this ask_human answer.
func checkAnswerReleased(ctx context.Context, t *Target, answerID string) (bool, error) {
	var used bool
	marker := checkReleasePrefix + answerID
	err := checkScanLog(ctx, t, func(_ string, rec artifact.Record, m map[string]any) bool {
		// The signed capsule's action_id names the answer a record ran on, so
		// the check survives a purged payload.
		if capsule, err := emit.DecodePayload(rec.Capsule); err == nil {
			if id, _ := capsule["action_id"].(string); strings.HasPrefix(id, marker+":") {
				used = true
				return true
			}
		}
		used = m != nil && m["kind"] == checkRecordKind && m["answer_capsule_id"] == answerID && m["human_answer_capsule_id"] != nil
		return used
	})
	return used, err
}

// errApprovalSpent is a person's answer that was already used: its claim
// is in the log, or an action record already ran on it. The command did not run.
var errApprovalSpent = InputError("approval used, command did not run, ask again: a new check answer is needed")

// claim takes the one-time claim on a person's answer before the action
// starts, as an entry of the profile's own CLL. The claim capsule is
// deterministic (its content depends only on the ask_human answer: fixed
// action id, operator and developer, and the answer's own timestamp), so
// every claimant seals the same capsule id, and the log's Append says whether
// this call inserted it first. Only the first inserter may start the action;
// a repeat, a retry after a crash and another profile or user sharing the log
// all find it already there. A crash after the claim leaves the answer spent:
// a new check answer is needed.
func (s checkSealer) claim(ctx context.Context, answer artifact.Record) (claimID string, err error) {
	record, err := s.claimRecord(answer)
	if err != nil {
		return "", err
	}
	// Another claimant, signing with another key, may put the same capsule id
	// first with a different envelope: a conflict is fine when the stored
	// claim is there to read, and the append below then decides who is first.
	if _, err = s.t.Artifacts.Get(ctx, record.CapsuleID); err != nil {
		if !errors.Is(err, artifact.ErrNotFound) {
			return "", err
		}
		if putErr := s.t.Artifacts.Put(ctx, record); putErr != nil {
			if _, err = s.t.Artifacts.Get(ctx, record.CapsuleID); err != nil {
				return "", putErr
			}
		}
	}
	id, err := hex.DecodeString(record.CapsuleID)
	if err != nil {
		return "", err
	}
	res, err := s.t.Log.Append(ctx, cll.AppendInput{Value: id, AppendedAt: time.Now().UTC()})
	if err != nil {
		return "", ErrPending
	}
	if res.Outcome != cll.AppendInserted {
		return record.CapsuleID, errApprovalSpent
	}
	return record.CapsuleID, nil
}

// claimRecord is the claim capsule for an ask_human answer: deterministic, so
// every claimant, and a later reader, derives the same capsule id.
func (s checkSealer) claimRecord(answer artifact.Record) (artifact.Record, error) {
	capsule, err := emit.DecodePayload(answer.Capsule)
	if err != nil {
		return artifact.Record{}, err
	}
	ts, _ := capsule["timestamp"].(string)
	at, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return artifact.Record{}, InputError("the check answer carries no readable timestamp")
	}
	body, _ := json.Marshal(map[string]any{"kind": checkClaimKind, "answer_capsule_id": answer.CapsuleID})
	return Seal(Request{
		Version: "capsule-seal-request/v1",
		Capsule: emit.Input{ActionID: "check-claim:" + answer.CapsuleID, ActionType: emit.ActionTypeFYI, Operator: "capsulectl", Developer: "capsulectl", Timestamp: at},
		Payload: body,
	}, s.key)
}

// NewRecordCommand is `record`: the governed action and the person's
// answer to a held one. publish stays the verb that seals a request.
func NewRecordCommand() *cobra.Command {
	group := &cobra.Command{Use: "record", Short: "Run an action behind the profile's check, recording the answer, or answer a held one"}
	group.AddCommand(newRecordActionCommand(), newRecordAnswerCommand())
	return group
}

func checkOperator(c *cobra.Command, p Profile) (operator, developer string) {
	operator, _ = c.Flags().GetString("operator")
	developer, _ = c.Flags().GetString("developer")
	if operator == "" {
		operator = p.Operator
	}
	if developer == "" {
		developer = "capsulectl"
	}
	return operator, developer
}

func newRecordActionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "action --name NAME [flags] -- COMMAND [ARG...]",
		Short: "Run COMMAND behind the profile's check plugin and record the answer and the action",
		Long: "Runs the profile's pinned check plugin (profile update --rules-checker, protocol " + CheckProtocol + ") on the action, " +
			"seals its answer as a capsule, and runs COMMAND only on allow. refuse, or a plugin that cannot answer, runs nothing (exit 8); " +
			"ask_human runs nothing until a person answers (exit 7; `record answer`, then --approval). With no check plugin pinned the command runs and the record says no check ran. " +
			"COMMAND's output goes to stderr; stdout is the JSON result.",
		Args: cobra.ArbitraryArgs,
		RunE: runRecordAction,
	}
	cmd.Flags().String("name", "", "The action's name, as the check plugin sees it")
	cmd.Flags().String("payload", "", "A file holding the action's payload; its digest goes to the plugin (the bytes too when the pin sets send_payload)")
	cmd.Flags().String("context", "", "A JSON object file of caller context for the plugin")
	cmd.Flags().String("operator", "", "The operator identity (default: the profile's)")
	cmd.Flags().String("developer", "", "The developer identity (default capsulectl)")
	cmd.Flags().String("approval", "", "The human-answer record file `record answer --out` wrote, to run an action a person approved")
	return cmd
}

type recordActionResult struct {
	Action          string   `json:"action"`
	Decision        string   `json:"decision"`
	Failure         string   `json:"failure,omitempty"`
	Ran             bool     `json:"ran"`
	ExitStatus      *int     `json:"exit_status,omitempty"`
	Signal          string   `json:"signal,omitempty"`
	AnswerCapsuleID string   `json:"answer_capsule_id,omitempty"`
	RecordCapsuleID string   `json:"record_capsule_id"`
	Reasons         []string `json:"reasons,omitempty"`
}

func runRecordAction(c *cobra.Command, args []string) (err error) {
	p, e := Selected(c)
	if e != nil {
		return e
	}
	if p.ReadOnly {
		return ErrReadOnlyCLL
	}
	if p.HasPluginLog() {
		return InputError("record action needs a profile whose log the core keeps; profile " + p.Name + " keeps its log in the capsulectl-" + p.LogOwner() + " plugin")
	}
	name, _ := c.Flags().GetString("name")
	if name == "" || len(args) == 0 {
		return InputError("record action needs --name and the command after --: capsulectl record action --name NAME -- COMMAND [ARG...]")
	}
	var payload, ctxBytes []byte
	if path, _ := c.Flags().GetString("payload"); path != "" {
		if payload, e = ReadInput(path); e != nil {
			return e
		}
	}
	if path, _ := c.Flags().GetString("context"); path != "" {
		if ctxBytes, e = ReadInput(path); e != nil {
			return e
		}
		var obj map[string]any
		if e = DecodeJSONAs("--context", ctxBytes, &obj); e != nil || len(ctxBytes) > checkMaxContext {
			return InputError("--context must be one JSON object file of at most 64 KiB")
		}
	}
	private, e := PrivateKey(p.Signing)
	if e != nil {
		return e
	}
	if e = RequirePublisherKey(p, private); e != nil {
		return e
	}
	t, e := OpenTarget(c.Context(), p, UsePublication)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, t.Close()) }()

	operator, developer := checkOperator(c, p)
	sealer := checkSealer{t: t, key: private, operator: operator, developer: developer}
	payloadDigest := "sha256:" + checkSHA256Hex(payload)
	program, e := exec.LookPath(args[0])
	if e != nil {
		return InputError("the command " + args[0] + " was not found: nothing was checked or run")
	}
	cwd, _ := os.Getwd()
	argvJSON, _ := json.Marshal(args)
	argvDigest := "sha256:" + checkSHA256Hex(argvJSON)
	actionDigest := checkActionDigest(name, payloadDigest, args, program, cwd, ctxBytes)
	pin := p.RulesChecker
	result := recordActionResult{Action: name}
	record := map[string]any{"action_name": name, "payload_digest": payloadDigest, "action_digest": actionDigest, "argv_digest": argvDigest}

	run := true
	var held error
	switch {
	case pin.Protocol != "" && pin.Protocol != CheckProtocol:
		return InputError("this profile's rules_checker names protocol " + pin.Protocol + ", which this capsulectl does not run; nothing was checked or run")
	case pin.Protocol == "":
		if c.Flags().Changed("approval") {
			return InputError("--approval answers an ask_human check, and this profile pins no check plugin")
		}
		result.Decision = checkNoneConfig
		record["check"] = checkNoneConfig
	case c.Flags().Changed("approval"):
		// A person answered a held ask_human: the plugin is not asked again.
		path, _ := c.Flags().GetString("approval")
		appr, e := checkApproval(c, t, sealer, pin, path, actionDigest)
		if errors.Is(e, errApprovalSpent) {
			// Say so on the record when we can: the command did not run, and
			// the claim (or the earlier run) that spent the approval is cited.
			spent := map[string]any{"action_name": name, "payload_digest": payloadDigest, "action_digest": actionDigest, "argv_digest": argvDigest,
				"check": "approval_spent", "answer_capsule_id": appr.AnswerID, "claim_capsule_id": appr.ClaimID, "ran": false}
			if req, rerr := sealer.request(checkRecordKind, actionDigest, spent); rerr == nil {
				if pub, perr := sealer.publish(c.Context(), req); perr == nil {
					fmt.Fprintln(c.ErrOrStderr(), "recorded as not run: "+pub.CapsuleID)
				}
			}
		}
		if e != nil {
			return e
		}
		decision, answerID, humanID := appr.Decision, appr.AnswerID, appr.HumanID
		record["check"], record["answer_capsule_id"], record["human_answer_capsule_id"] = "answered", answerID, humanID
		result.AnswerCapsuleID = answerID
		if decision == DecisionAllow {
			result.Decision = "allow_by_human"
		} else {
			run, held = false, ErrRefused
			result.Decision = "refuse_by_human"
		}
	default:
		in := CheckInput{Schema: CheckInputSchema, Action: CheckAction{Name: name, PayloadDigest: payloadDigest, ArgvDigest: argvDigest}, Identity: CheckIdentity{Operator: operator, Developer: developer}}
		if pin.SendPayload && payload != nil {
			if !json.Valid(payload) {
				return InputError("send_payload needs --payload to be a JSON file")
			}
			in.Action.Payload = payload
		}
		if ctxBytes != nil {
			in.Context = ctxBytes
		}
		input, _ := json.Marshal(in)
		out := runCheckPlugin(c.Context(), pin, input)
		answer := map[string]any{"action_digest": actionDigest, "input_sha256": checkSHA256Hex(input), "effective_decision": out.Decision, "raw_output_sha256": out.RawSHA256}
		if out.Failure != "" {
			answer["failure"], answer["failure_detail"] = out.Failure, out.Detail
		}
		if out.Truncated {
			answer["raw_output_truncated"] = true
		}
		if out.Result != nil {
			answer["answer"], answer["plugin"], answer["reasons"] = out.Result, out.Result.Plugin, out.Result.Reasons
		}
		req, e := sealer.request(checkAnswerKind, actionDigest, answer)
		if e != nil {
			return e
		}
		if out.Result != nil {
			// A conforming answer is bound byte for byte as the capsule's
			// agent_output, beside the parsed copy in the payload.
			req.AgentOutput = json.RawMessage(out.Raw)
		}
		// Nothing runs unless the answer is sealed and appended first.
		pub, e := sealer.publish(c.Context(), req)
		if e != nil {
			return e
		}
		result.AnswerCapsuleID, result.Decision, result.Failure = pub.CapsuleID, out.Decision, out.Failure
		record["check"], record["answer_capsule_id"] = "answered", pub.CapsuleID
		if out.Result != nil {
			for _, r := range out.Result.Reasons {
				result.Reasons = append(result.Reasons, r.Code+": "+r.Text)
			}
		} else {
			result.Reasons = []string{out.Failure + ": " + out.Detail}
		}
		switch out.Decision {
		case DecisionAllow:
		case DecisionAskHuman:
			run, held = false, ErrPaused
		default:
			run, held = false, ErrRefused
		}
	}

	// exitErr is the command's own failure, reported as exit 1 so the core's
	// states (4 pending, 7 held, 8 refused) are never confused with a child's
	// exit status, which the result and the record carry exactly.
	var exitErr error
	if run {
		cmd := exec.CommandContext(c.Context(), program, args[1:]...)
		cmd.Args[0] = args[0]
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c.InOrStdin(), c.ErrOrStderr(), c.ErrOrStderr()
		if startErr := cmd.Start(); startErr != nil {
			record["start_error"] = firstLine(startErr.Error())
			fmt.Fprintln(c.ErrOrStderr(), "the action could not be started: "+firstLine(startErr.Error()))
			exitErr = &PluginExit{Code: 1}
		} else {
			result.Ran = true
			code := 0
			if waitErr := cmd.Wait(); waitErr != nil {
				var ee *exec.ExitError
				if errors.As(waitErr, &ee) {
					code = ee.ExitCode()
					if code < 0 {
						record["signal"], result.Signal = ee.String(), ee.String()
					}
				} else {
					code = -1
				}
				exitErr = &PluginExit{Code: 1}
			}
			result.ExitStatus = &code
		}
	}
	record["ran"], record["decision"] = result.Ran, result.Decision
	if result.ExitStatus != nil {
		record["exit_status"] = *result.ExitStatus
	}
	var idPrefix []string
	if id, ok := record["answer_capsule_id"].(string); ok && record["human_answer_capsule_id"] != nil {
		idPrefix = []string{checkReleasePrefix + id}
	}
	req, e := sealer.request(checkRecordKind, actionDigest, record, idPrefix...)
	if e != nil {
		return e
	}
	pub, e := sealer.publish(c.Context(), req)
	if e != nil {
		if result.Ran {
			// The command already ran: report the record as pending and
			// hand over the frozen request, so `publish --request` finishes
			// it and nothing runs twice.
			frozen, _ := json.Marshal(req)
			fmt.Fprintf(c.ErrOrStderr(), "the action ran but its record is not sealed; finish it with `capsulectl publish --request FILE` on this request:\n%s\n", frozen)
			return errors.Join(ErrPending, e)
		}
		return e
	}
	result.RecordCapsuleID = pub.CapsuleID
	if e = Output(c, result); e != nil {
		return e
	}
	if held != nil {
		return held
	}
	return exitErr
}

// checkApproval verifies a person's answer file for this action without
// asking the plugin again: it is signed by a pinned approver key, answers an
// ask_human check answer this profile's own log holds (signed by a trusted
// key, for the same action digest), and no earlier action record cites it.
// approvalResult is what a verified approval releases: the person's decision,
// the ask_human answer and approval it rests on, and the claim that spent it.
type approvalResult struct {
	Decision, AnswerID, HumanID, ClaimID string
}

// errAgentKeyApprover refuses an approver_keys pin that holds the profile's own
// signing key: the agent's own key may not answer.
var errAgentKeyApprover = InputError("approver_keys must not contain the profile's own signing key: the agent's own key may not answer")

// checkNoOwnKey fails when keys holds the public half of the private key.
func checkNoOwnKey(keys []ed25519.PublicKey, private ed25519.PrivateKey) error {
	own := private.Public().(ed25519.PublicKey)
	for _, k := range keys {
		if k.Equal(own) {
			return errAgentKeyApprover
		}
	}
	return nil
}

func checkApproval(c *cobra.Command, t *Target, sealer checkSealer, pin ProfileRulesChecker, path, actionDigest string) (res approvalResult, err error) {
	var answerID string
	keys, err := ParseKeys(pin.ApproverKeys)
	if err != nil {
		return res, err
	}
	if err = checkNoOwnKey(keys, sealer.key); err != nil {
		return res, err
	}
	if len(keys) == 0 {
		return res, InputError("no approver_keys are pinned for this profile's check plugin, so no human answer can be accepted")
	}
	rec, err := readRecord(path)
	if err != nil {
		return res, err
	}
	m, err := verifiedPayload(rec, keys)
	if err != nil {
		return res, InputError(fmt.Sprintf("the --approval file is not a verified answer of a pinned approver key: %v", err))
	}
	if m["kind"] != checkHumanKind {
		return res, InputError("the approval file is not a record answer capsule")
	}
	answerID, _ = m["check_answer_capsule_id"].(string)
	if m["action_digest"] != actionDigest || answerID == "" {
		return res, InputError("the --approval file answers another action than this command: run the command it was given for")
	}
	answerRec, err := t.Artifacts.Get(c.Context(), answerID)
	if err != nil {
		return res, InputError("this profile's log holds no check answer for the approval")
	}
	trusted, err := ParseKeys(t.Profile.TrustedKeys)
	if err != nil {
		return res, err
	}
	am, err := verifiedPayload(answerRec, trusted)
	if err != nil {
		return res, InputError(fmt.Sprintf("the check answer the --approval file answers does not verify: %v", err))
	}
	if held, err := checkAnswerHeldInLog(c.Context(), t, answerID); err != nil {
		return res, err
	} else if !held {
		return res, InputError("this profile's log does not hold the check answer the --approval file answers")
	}
	if am["kind"] != checkAnswerKind || am["effective_decision"] != DecisionAskHuman || am["action_digest"] != actionDigest {
		return res, InputError("the approval does not answer an ask_human check of this action")
	}
	if used, err := checkAnswerReleased(c.Context(), t, answerID); err != nil {
		return res, err
	} else if used {
		claimRec, _ := sealer.claimRecord(answerRec)
		return approvalResult{AnswerID: answerID, ClaimID: claimRec.CapsuleID}, errApprovalSpent
	}
	d, _ := m["decision"].(string)
	if d != DecisionAllow && d != DecisionRefuse {
		return res, InputError("the approval's decision must be allow or refuse")
	}
	// The claim comes last, after every check that can refuse, and before
	// anything runs. A refusal ends the request: it is claimed too.
	claimID, err := sealer.claim(c.Context(), answerRec)
	if err != nil {
		return approvalResult{AnswerID: answerID, ClaimID: claimID}, err
	}
	return approvalResult{Decision: d, AnswerID: answerID, HumanID: rec.CapsuleID, ClaimID: claimID}, nil
}

func newRecordAnswerCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "answer --check FILE (--allow | --refuse) --reason TEXT --out FILE",
		Short: "Answer a held ask_human check as a person: seal the answer and write the record file the agent passes as --approval",
		Args:  NoArgs,
		RunE: func(c *cobra.Command, _ []string) (err error) {
			p, e := Selected(c)
			if e != nil {
				return e
			}
			if p.ReadOnly {
				return ErrReadOnlyCLL
			}
			if p.HasPluginLog() {
				return InputError("record answer needs a profile whose log the core keeps")
			}
			allow, _ := c.Flags().GetBool("allow")
			refuse, _ := c.Flags().GetBool("refuse")
			reason, _ := c.Flags().GetString("reason")
			out, _ := c.Flags().GetString("out")
			checkPath, _ := c.Flags().GetString("check")
			if allow == refuse || reason == "" || out == "" {
				return InputError("record answer needs exactly one of --allow or --refuse, a --reason and an --out file")
			}
			rec, e := readRecord(checkPath)
			if e != nil {
				return e
			}
			trusted, e := ParseKeys(p.TrustedKeys)
			if e != nil {
				return e
			}
			m, e := verifiedPayload(rec, trusted)
			if e != nil {
				return InputError(fmt.Sprintf("the --check file is not a verified answer of a key this profile trusts: %v", e))
			}
			if m["kind"] != checkAnswerKind || m["effective_decision"] != DecisionAskHuman {
				return InputError("--check must be an ask_human check answer record")
			}
			digest, _ := m["action_digest"].(string)
			if len(digest) != 64 {
				return InputError("the check answer carries no action digest")
			}
			private, e := PrivateKey(p.Signing)
			if e != nil {
				return e
			}
			if e = RequirePublisherKey(p, private); e != nil {
				return e
			}
			t, e := OpenTarget(c.Context(), p, UsePublication)
			if e != nil {
				return e
			}
			defer func() { err = errors.Join(err, t.Close()) }()
			operator, developer := checkOperator(c, p)
			sealer := checkSealer{t: t, key: private, operator: operator, developer: developer}
			decision := DecisionAllow
			if refuse {
				decision = DecisionRefuse
			}
			req, e := sealer.request(checkHumanKind, digest, map[string]any{"check_answer_capsule_id": rec.CapsuleID, "action_digest": digest, "decision": decision, "reason": reason})
			if e != nil {
				return e
			}
			pub, e := sealer.publish(c.Context(), req)
			if e != nil {
				return e
			}
			sealed, e := t.Artifacts.Get(c.Context(), pub.CapsuleID)
			if e != nil {
				return e
			}
			b, e := json.Marshal(sealed)
			if e != nil {
				return e
			}
			if e = os.WriteFile(out, b, 0o600); e != nil {
				return e
			}
			return Output(c, map[string]any{"capsule_id": pub.CapsuleID, "decision": decision, "out": out})
		},
	}
	cmd.Flags().String("check", "", "The ask_human check answer record file (capsulectl get --raw --output)")
	cmd.Flags().Bool("allow", false, "Allow the action")
	cmd.Flags().Bool("refuse", false, "Refuse the action")
	cmd.Flags().String("reason", "", "Why")
	cmd.Flags().String("out", "", "Write the answer's record file here")
	cmd.Flags().String("operator", "", "The operator identity (default: the profile's)")
	cmd.Flags().String("developer", "", "The developer identity (default capsulectl)")
	return cmd
}
