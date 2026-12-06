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

	checkAnswerKind  = "check-answer/v0"
	checkRecordKind  = "check-action-record/v0"
	checkHumanKind   = "check-human-answer/v0"
	checkNoneConfig  = "none_configured"
	checkMaxOutput   = RulesMaxOutput
	checkMaxContext  = 64 << 10
	DecisionAllow    = "allow"
	DecisionRefuse   = "refuse"
	DecisionAskHuman = "ask_human"
)

// ErrRefused is a governed action the check did not let run: refused, or a
// configured check that could not answer. Nothing ran; the answer is sealed.
var ErrRefused = errors.New("refused: the check did not allow this action")

type CheckAction struct {
	Name          string          `json:"name"`
	PayloadDigest string          `json:"payload_digest"`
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
		o.Raw, o.RawSHA256 = raw, hex.EncodeToString(sum[:])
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
// payload digest, the exact argv and the context it was checked with.
func checkActionDigest(name, payloadDigest string, argv []string, context []byte) string {
	b, _ := json.Marshal(struct {
		Name          string   `json:"name"`
		PayloadDigest string   `json:"payload_digest"`
		Argv          []string `json:"argv"`
		ContextDigest string   `json:"context_digest"`
	}{name, payloadDigest, argv, checkSHA256Hex(context)})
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

func (s checkSealer) request(kind, digest string, payload map[string]any) (Request, error) {
	payload["kind"] = kind
	body, err := json.Marshal(payload)
	if err != nil {
		return Request{}, err
	}
	now := time.Now().UTC()
	return Request{
		Version: "capsule-seal-request/v1",
		Capsule: emit.Input{
			ActionID:   fmt.Sprintf("%s:%s:%d", kind, digest[:16], now.UnixNano()),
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

// checkRecordCites reports whether an earlier action record in the log
// already cites approvalID, which makes a human answer single use.
func checkRecordCites(ctx context.Context, t *Target, approvalID string) (bool, error) {
	var after uint64
	for {
		entries, err := t.Log.ScanEntries(ctx, after, 500)
		if err != nil {
			return false, err
		}
		if len(entries) == 0 {
			return false, nil
		}
		for _, e := range entries {
			after = e.Seq
			rec, err := t.Artifacts.Get(ctx, hex.EncodeToString(e.Value))
			if err != nil {
				continue
			}
			m, err := checkPayloadOf(rec)
			if err != nil || m["kind"] != checkRecordKind {
				continue
			}
			if m["human_answer_capsule_id"] == approvalID {
				return true, nil
			}
		}
	}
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
	actionDigest := checkActionDigest(name, payloadDigest, args, ctxBytes)
	pin := p.RulesChecker
	result := recordActionResult{Action: name}
	record := map[string]any{"action_name": name, "payload_digest": payloadDigest, "action_digest": actionDigest, "argv_digest": checkSHA256Hex([]byte(strings.Join(args, "\x00")))}

	run := true
	var held error
	switch {
	case pin.Protocol != CheckProtocol:
		result.Decision = checkNoneConfig
		record["check"] = checkNoneConfig
	case c.Flags().Changed("approval"):
		// A person answered a held ask_human: the plugin is not asked again.
		path, _ := c.Flags().GetString("approval")
		decision, answerID, humanID, e := checkApproval(c, t, pin, path, actionDigest)
		if e != nil {
			return e
		}
		record["check"], record["answer_capsule_id"], record["human_answer_capsule_id"] = "answered", answerID, humanID
		result.AnswerCapsuleID = answerID
		if decision == DecisionAllow {
			result.Decision = "allow_by_human"
		} else {
			run, held = false, ErrRefused
			result.Decision = "refuse_by_human"
		}
	default:
		in := CheckInput{Schema: CheckInputSchema, Action: CheckAction{Name: name, PayloadDigest: payloadDigest}, Identity: CheckIdentity{Operator: operator, Developer: developer}}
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
		if out.Result != nil {
			answer["answer"], answer["plugin"], answer["reasons"] = out.Result, out.Result.Plugin, out.Result.Reasons
		}
		req, e := sealer.request(checkAnswerKind, actionDigest, answer)
		if e != nil {
			return e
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

	var exitErr error
	if run {
		result.Ran = true
		cmd := exec.CommandContext(c.Context(), args[0], args[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c.InOrStdin(), c.ErrOrStderr(), c.ErrOrStderr()
		code := 0
		if runErr := cmd.Run(); runErr != nil {
			var ee *exec.ExitError
			if errors.As(runErr, &ee) {
				code = ee.ExitCode()
			} else {
				code = 127
			}
			exitErr = &PluginExit{Code: max(code, 1)}
		}
		result.ExitStatus = &code
	}
	record["ran"], record["decision"] = result.Ran, result.Decision
	if result.ExitStatus != nil {
		record["exit_status"] = *result.ExitStatus
	}
	req, e := sealer.request(checkRecordKind, actionDigest, record)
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
func checkApproval(c *cobra.Command, t *Target, pin ProfileRulesChecker, path, actionDigest string) (decision, answerID, humanID string, err error) {
	keys, err := ParseKeys(pin.ApproverKeys)
	if err != nil {
		return "", "", "", err
	}
	if len(keys) == 0 {
		return "", "", "", InputError("no approver_keys are pinned for this profile's check plugin, so no human answer can be accepted")
	}
	rec, err := readRecord(path)
	if err != nil {
		return "", "", "", err
	}
	if _, err = artifact.Verify(rec, keys); err != nil {
		return "", "", "", InputError(fmt.Sprintf("the --approval file is not signed by a pinned approver key: %v", err))
	}
	m, err := checkPayloadOf(rec)
	if err != nil || m["kind"] != checkHumanKind {
		return "", "", "", InputError("the approval file is not a record answer capsule")
	}
	answerID, _ = m["check_answer_capsule_id"].(string)
	if m["action_digest"] != actionDigest || answerID == "" {
		return "", "", "", InputError("the --approval file answers another action than this command: run the command it was given for")
	}
	answerRec, err := t.Artifacts.Get(c.Context(), answerID)
	if err != nil {
		return "", "", "", InputError("this profile's log holds no check answer for the approval")
	}
	trusted, err := ParseKeys(t.Profile.TrustedKeys)
	if err != nil {
		return "", "", "", err
	}
	if _, err = artifact.Verify(answerRec, trusted); err != nil {
		return "", "", "", InputError(fmt.Sprintf("the check answer the --approval file answers does not verify: %v", err))
	}
	am, err := checkPayloadOf(answerRec)
	if err != nil || am["kind"] != checkAnswerKind || am["effective_decision"] != DecisionAskHuman || am["action_digest"] != actionDigest {
		return "", "", "", InputError("the approval does not answer an ask_human check of this action")
	}
	if used, err := checkRecordCites(c.Context(), t, rec.CapsuleID); err != nil {
		return "", "", "", err
	} else if used {
		return "", "", "", InputError("the approval was already used for an earlier action record")
	}
	d, _ := m["decision"].(string)
	if d != DecisionAllow && d != DecisionRefuse {
		return "", "", "", InputError("the approval's decision must be allow or refuse")
	}
	return d, answerID, rec.CapsuleID, nil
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
			if _, e = artifact.Verify(rec, trusted); e != nil {
				return InputError(fmt.Sprintf("the --check file is not signed by a key this profile trusts: %v", e))
			}
			m, e := checkPayloadOf(rec)
			if e != nil || m["kind"] != checkAnswerKind || m["effective_decision"] != DecisionAskHuman {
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
