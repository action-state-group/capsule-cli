# Check plugins: the `check-plugin/v0` contract

A check plugin answers one question before an agent acts: **may this action go
ahead?** This document is the whole contract. A plugin author needs nothing
else, and `capsulectl` knows no plugin by name: any executable that speaks this
contract is run the same way, and every answer it gives is sealed.

## Where it sits

```
agent ──> capsulectl record action --name NAME -- COMMAND
              │  1. run the pinned check plugin (input on stdin, one answer on stdout)
              │  2. seal the answer as a capsule (answer capsule), whoever answered
              │  3. allow: run COMMAND.  refuse / ask_human / failure: do not
              └─ 4. seal the action record, which cites the answer capsule
```

`record action` and `record answer` sit in the Record group beside `publish`; no new verb outside the four. Only commands run through `record action` are governed. Verbs that
seal records on their own (`publish`) are not gated by it. `record action` and
`record answer` need a profile whose log the core keeps; a profile whose log a plugin
keeps is refused with that message, and the plugin's own verbs are gated by that
plugin routing its checker through this contract.

## Configuring a plugin

The plugin is the executable the profile's `rules_checker` pin names, with
`protocol` set. The pin is the user's policy, never the agent's (`profile update
--rules-checker FILE`):

```json
{"command": ["/usr/local/lib/capsulectl/plugins/check-allowlist", "--allow", "send-payment"],
 "protocol": "check-plugin/v0",
 "timeout": "10s",
 "approver_keys": ["<64 hex Ed25519 public key of a person who may answer ask_human>"],
 "send_payload": false}
```

- The executable lives under a trusted plugin root and is pinned by its SHA-256;
  the core runs a private copy of the bytes it hashed. A swapped executable is a
  plugin that cannot answer (below).
- `timeout` defaults to 10s and is at most 60s.
- `send_payload` is off by default: the plugin receives the payload digest only.
- A pin without `protocol` is the older rules checker and is not run by `record action`.
  `protocol` takes no `kind`, definition digests or roles.

## Input: `check-plugin-input/v0`

One JSON object on stdin ([schema](../schemas/check-plugin-input-v0.json);
vectors in [schemas/check-plugin-vectors](../schemas/check-plugin-vectors)):

```json
{"schema":"check-plugin-input/v0",
 "action":{"name":"send-payment","payload_digest":"sha256:<64 hex>","argv_digest":"sha256:<64 hex>","payload":{"...":"only with send_payload"}},
 "identity":{"operator":"alice","developer":"acme-agent-team"},
 "context":{"profile":"work","task":"free JSON object from the caller"}}
```

`payload_digest` is the SHA-256 of the `--payload` file's bytes (of nothing when
there is none); `argv_digest` is the SHA-256 of the JSON array of the command's argv.
The plugin judges this declared action. The core binds the action digest (below) to
what it then runs but does not sandbox the command. The core sends no environment beyond `PATH` and `HOME`.

## Output: `check-plugin-result/v0`

Exactly one JSON object on stdout, exit status 0, with `reasons` always present as an array (may be empty only for `allow`) ([schema](../schemas/check-plugin-result-v0.json)):

```json
{"schema":"check-plugin-result/v0",
 "decision":"allow",
 "reasons":[{"code":"on_allow_list","text":"send-payment is on the allow-list"}],
 "plugin":{"name":"allowlist","version":"0.1.0"}}
```

`decision` is exactly one of `allow`, `refuse`, `ask_human`. `reasons` has at
least one entry (a `code` and a `text`) for `refuse` and `ask_human`. `plugin.name`
and `plugin.version` identify the plugin and are sealed with the answer. Any
other member, a second JSON value or another decision is not a conforming answer.

## What the core does with each answer

| Answer | The action | Exit | Recorded |
|---|---|---|---|
| `allow` | runs | 0, or 1 if the command failed | answer capsule, then action record (`ran: true`, exit status) |
| `refuse` | does not run | 8 | answer capsule, action record (`ran: false`) |
| `ask_human` | does not run until a person answers | 7 | answer capsule, action record (`ran: false`) |
| plugin cannot answer | does not run | 8 | answer capsule with the failure class and the digest of the raw output, action record |
| no operator (no `--operator`, and the profile has none) | does not run | 2 | nothing: refused before the plugin runs, an approval is read or the command starts; the message names `--operator` and the profile's operator |
| approval already used | does not run | 2 | action record (`check: approval_spent`, `ran: false`) citing the claim; message "approval used, command did not run, ask again" |
| no check plugin pinned | runs | 0, or 1 if the command failed | action record says `check: none_configured` |

The command's own exit status is never the CLI's exit status: a non-zero child
exits 1, and its exact status (or the signal that ended it) is in the JSON result and
the action record, so 4, 7 and 8 always mean pending, held and refused. A command that
is not found is refused before anything is checked (exit 2); one that is found but fails to
start is recorded with `ran: false` and a `start_error`. A signal that ended the command is
in the result's `signal`.

A plugin that cannot answer is any of: the pinned executable missing, untrusted
or changed (`unavailable`); no answer within the timeout (`timeout`); a non-zero
exit or a kill (`crashed`); output that is not one JSON value (`malformed`);
output over 1 MiB, or JSON that breaks the contract above (`nonconforming`). Each
is a `refuse`: nothing ever runs because a check failed to answer.

The answer capsule is sealed and appended before the command starts; if that
fails the command does not run. If the command ran and the action record cannot be
sealed, the exit is the pending class (4) and the frozen record request is printed
so `capsulectl publish --request FILE` completes it without running anything again.

### The capsules

The answer and the action record (and a claim, when a person's approval is used) are `fyi` capsules of the profile's log, signed with its key, with a JSON
payload whose `kind` names them:

- `check-answer/v0`: `action_digest`, `input_sha256`, `effective_decision`, the
  plugin's `answer` verbatim as parsed, its `plugin` identity, `reasons`,
  `raw_output_sha256`, and `failure` and `failure_detail` when it could not answer.
- `check-claim/v0`: `answer_capsule_id`, sealed once per `ask_human` answer when a person's approval is used.
- `check-action-record/v0`: `action_name`, `payload_digest`, `action_digest`,
  `check` (`answered`, `approval_spent` or `none_configured`), `answer_capsule_id` (the link to the
  answer, an exact digest binding), `human_answer_capsule_id` when a person's
  answer released it, `ran`, `decision` and `exit_status`.

`action_digest` is the SHA-256 of the action's name, payload digest, exact argv, the
program path it resolves to, the working directory and the context digest, so an
approval binds to the action as it runs. The conforming answer's bytes are also bound
as the capsule's `agent_output` (an original-bound attachment).

## `ask_human`

The command does not run and the core exits 7. A person answers with their own
profile:

```
capsulectl get --profile agent --capsule-id ANSWER_ID --raw --output answer.json
capsulectl record answer --profile person --check answer.json --allow --reason "checked with the owner" --out approval.json
capsulectl record action --profile agent --name NAME --approval approval.json -- COMMAND
```

The rerun does not ask the plugin again. It runs only if the approval file is
signed by a key in the pin's `approver_keys` (never the agent's own key: a pin that holds the
profile's own signing key is refused when pinned and again when an approval arrives), answers an `ask_human` answer capsule of this profile's log
for the same `action_digest`, that answer is an entry of this profile's own log, and
no earlier action record ran on a person's answer to it. Both the approval and the
answer must be signed capsules whose payload is the original the signature commits to
(an unbound attachment is refused). The answer is claimed once, before the command
starts: the core appends a claim capsule (`check-claim/v0`, deterministic: its content depends only
on the `ask_human` answer, so every claimant seals the same capsule id) to the profile's own log, and
the log's append says whether this call inserted it first. Only the first inserter starts the command;
a repeat, a retry and another profile or user sharing the log find it taken. A run that crashed after
the claim leaves the approval spent, with no action record citing the claim. The next `record action` on
it says so plainly ("approval used, command did not run, ask again"), writes an action record that
says not run (`check: approval_spent`, citing the claim) when it can, and a new check answer is
needed. An action record that ran on a person's answer also carries that answer's id in its signed
`action_id` (`check-release:<answer id>:...`), so a purged payload does not hide it.

Single use holds within one log. Two profiles on separate logs are not protected from each other,
and nothing here promises that they are. With no `approver_keys` pinned, nothing can be approved.
A `--refuse` answer ends the request and is recorded the same way.

## Gating a plugin's own verbs (Go API)

A plugin that keeps its own log gates its own verbs by calling the same code
`record action` calls, through the `cli` package's exported check API. The
plugin supplies a `CheckLog` over its log; everything else is the contract
above, unchanged.

This API is one implementation of the contract above, for plugins written in Go.
A plugin in another language implements the contract directly; nothing in the
contract depends on this API. The API follows the capsule-cli module's version:
before 1.0, a release may change it, and the release notes say so.

```go
checker := cli.Checker{
    Log: myLog,            // implements cli.CheckLog over the plugin's own log
    Key: signingKey,       // signs every capsule; never an approver
    Trusted: trustedKeys,  // the keys the log's check answers may be signed with
    Pin: pin,              // the profile's rules_checker pin (protocol check-plugin/v0)
    Operator: operator,    // Operator and Developer are the identity fields
    Developer: developer,  // the contract's input carries
}
digest := cli.CheckActionDigest(name, payloadDigest, argv, program, cwd, contextBytes)
out, err := checker.Run(ctx, cli.CheckInput{ /* action, identity, context */ })
if err != nil {
    return err // the input broke the contract: nothing ran
}
answerID, err := checker.SealAnswer(ctx, digest, out)
if err != nil {
    return err // not sealed: do not run the action
}
if out.Decision == cli.DecisionAllow {
    // run the action, then seal its record (SealActionRecord)
}
```

Sealing the answer does not allow the action: a `refuse`, an `ask_human` and a
plugin failure are sealed too. Run the action only when `SealAnswer` succeeded and
`out.Decision` is `allow`.

`Trusted` is not `approver_keys` and not the trusted plugin root: it is the keys
whose signatures the log's own answer capsules may carry. `approver_keys` (in the
pin) are the people who may answer.

To sign with ML-DSA, set `Identity`, an `*emit.SigningIdentity` (a pointer, from
`github.com/action-state-group/capsule-emit/go`):

```go
identity, err := emit.NewMLDSA65SigningIdentity(privateKey) // privateKey is an *mldsa.PrivateKey
if err != nil {
    return err
}
checker.Identity = &identity // signs every new capsule instead of Key
```

Also list the trusted ML-DSA keys of the log's answers in `TrustedCOSE`, and make
the log a `CheckIdentityLog`: `PublishWith(ctx, req, identity)` does what
`Publish` does, sealing with that identity and only that one. Approver keys stay
Ed25519.

`Key` may stay set during the move from Ed25519. It then signs nothing, but still
counts as the checker's own: `FindActionRecord` keeps finding records the earlier
Ed25519 signer sealed, and `approver_keys` must still not hold it. To approve an
`ask_human` answer sealed before the move, keep that signer's public key in
`Trusted`.

`CheckLog` has four methods, all on the plugin's one log:

| Method | What it must do |
|---|---|
| `Publish(ctx, req, key)` | Seal `req` with `key`, and only `key`, and append it. Signing with `key` only is the log's duty: the API does not read the capsule back, so a wrongly signed capsule is not caught when it is sealed, and an `allow` still runs. Later reads check a signature against the checker's keys, not against which one the log was given: `Approve` accepts a check answer signed by any key in `Trusted` or `TrustedCOSE` (and an approval signed by a pinned approver key), and `FindActionRecord` counts a record signed by any of the checker's own signers (`Key`, and `Identity` when set; see below). |
| `Get(ctx, id)` | Return a capsule by the id `Publish` returned, or `artifact.ErrNotFound`. |
| `Entries(ctx, fn)` | Call `fn` on every record of the log in order until it returns true. Skip an entry only when the log holds the id but no capsule; any other unreadable record is an error. |
| `Claim(ctx, rec)` | Store `rec` and append its id only if it is not there yet, as one atomic insert-if-absent, and say whether this call inserted it. This is the one place the API relies on the log for atomicity, as the core's log append does: a `Claim` that is not atomic voids single use. |

What the API does, and the caller does not have to:

- **`Run`** runs the pinned plugin exactly as `record action` does (private hashed copy, timeout, a 1 MiB limit on the plugin's answer, strict parse) and returns a `CheckOutcome`: the effective decision (never `allow` on a failure), the failure class (`CheckFailureUnavailable`, `CheckFailureTimeout`, `CheckFailureCrashed`, `CheckFailureMalformed` or `CheckFailureNonconforming`), the parsed answer and the plugin's verbatim bytes (`Raw`). It returns an error only when the caller's input breaks the contract before any plugin runs: a pin of another protocol, a payload that is not JSON, or a context over 64 KiB or not one JSON object. The payload reaches the plugin only when the pin sets `send_payload`.
- **`SealAnswer`** seals the answer capsule and returns its id. It trusts only `Raw`: a conforming answer is parsed from those bytes again and bound byte for byte as the capsule's `agent_output`, whatever the other fields of the outcome say; a failure is sealed as a `refuse`. The sealed capsules carry the payload's digest, never the payload. `Raw` and the reasons are sealed verbatim, so a plugin must not put payload content or a counterparty's data in its reasons.
- **`Approve`** checks that: the approval is signed by a pinned approver key, never `Key`; it answers an `ask_human` entry of this log, signed by a trusted key, for the same action digest; and no action record cites it yet. Then it claims the approval, as its last step. Only the caller whose `Claim` inserted gets the person's decision (`allow` or `refuse`); anyone else gets `ErrApprovalSpent`, a `Claim` failure gives `ErrCheckClaim` wrapping the cause, and an `approver_keys` pin that holds `Key` gives `ErrAgentKeyApprover` (fix the pin: the agent's own key may not answer). `Approve` returns an `Approval`: `AnswerID` and `HumanID` are the `answer_capsule_id` and `human_answer_capsule_id` of the action record, and `ClaimID` is the claim a not-run record cites. In every error case the action does not run. When `Claim` is atomic, two callers presenting the same approval at once see exactly one proceed; this holds within one log, and two logs are not protected from each other.
- **`ActionRecordRequest`**, **`SealActionRecord`** and **`PublishFrozen`** build, seal and complete the action record. A record that cites both `answer_capsule_id` and `human_answer_capsule_id` gets an `action_id` starting with `check-release:<answer id>`, inside the signed record, which is how the answer is later found spent. `SealActionRecord` returns the frozen request even when sealing fails: after an action that already ran, report it pending, and complete it with `PublishFrozen`. Nothing runs again.
- **`FindActionRecord(ctx, answerID, humanAnswerID)`** says whether the log already holds the record of a run, signed by the checker's own signer (`Identity`, and `Key` when it is also set, so records sealed before a move to ML-DSA are still found), so a completion does not seal a second record. The caller serializes the completion: `FindActionRecord` then `PublishFrozen` under one lock (a plugin's session lock does), because the API does not dedupe two callers that both find nothing. The hold record written when the plugin first said `ask_human` is not the record of the run. The lookup follows four rules:
  - `humanAnswerID` is empty for a plugin's own answer.
  - A record with a readable payload counts only if it names exactly these ids.
  - A release record whose payload was purged is found by the `check-release:` marker in its signed `action_id`, which names the answer but not the person's approval.
  - Any other record with no readable payload is not found.

A crash after a successful `Approve` and before the action record leaves the approval spent, as for `record action`: the next call gets `ErrApprovalSpent`. The caller shows the person the message of `ErrApprovalSpent` ("approval used, command did not run, ask again: a new check answer is needed"), and seals a not-run record that cites the claim (`SealActionRecord` with `ran` false and `check` `approval_spent`), as `record action` does; a new check answer is needed.

## Writing a plugin

See [examples/check-allowlist](../examples/check-allowlist): a static allow-list in
about forty lines, with the skill it ships. Every check plugin ships its own skill;
the base `capsulectl` skill says only to run the installed check before a
consequential action and record its answer.
