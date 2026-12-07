---
name: capsulectl
description: Call the capsulectl verb surface to record, ask for, verify and show Agent Action Capsules — never to reason about business meaning or invent a workflow beyond the verbs listed below.
---

# capsulectl

This skill may call verbs, validate a contract, request evidence, verify a bundle, or open a result — nothing else. It never reasons about business meaning, and never invents a workflow beyond the verb surface below.

## Guardrails

**May:**

- call only the verbs listed in this file
- validate a contract
- run `discover` against a scope file supplied by the operator
- request evidence
- verify a bundle
- open a result

**Must never:**

- create or modify a scope file, Evidence Contract, or licence
- invent a relationship between a requirement and an evidence source
- modify, summarize, reinterpret, or restate the output of `verify`
- describe self-attested evidence as witnessed, countersigned, or independently verified
- transmit data off-machine without first showing exactly what will be transmitted

**Approval points:**

- Stop and ask a human before the first witness registration from a new key.
- Stop and ask a human before any publish operation.
- Stop and ask a human before `discover` traverses a root not already authorized by the scope file.
- Stop and ask a human whenever a command fails because of a licence, plugin, or authorization requirement.

**Evidence policy:**

Every consequential action taken by this skill must produce an evidence record. If evidence generation fails, report `evidence unavailable`, stop before the next consequential action, and do not infer that the underlying action failed to occur.

## The four verbs

Agent work uses four verbs: **record** what was done, **ask** for evidence or
answer a request, **verify** what you get, and **show** a record.
This skill has commands for record, ask, verify and show; the rows below map
each to its command.

| Verb | Command | Args | When | Emits | How |
|---|---|---|---|---|---|
| record | `publish` | `--profile NAME --request FILE` | Seal a capsule-seal-request/v1, persist its artifacts, and append it to the CLL in one step — the primary way the skill records that it took an action with a real, durable effect. | (publish's own result IS the capsule; no wrapper) | primary action (running it *is* the record) |
| record | `cll append` | `--profile NAME --capsule FILE` | Add an already-sealed, already-verified Capsule (one with no missing original bindings) to the log as a new entry. | (the appended Capsule itself is the record; no wrapper capsule) | primary action (running it *is* the record) |
| record | `cll checkpoint create` | `--profile NAME` | Sign a checkpoint over the log's current tip, once a record you will bundle or disclose has been appended. It sends nothing. | (a signed checkpoint in the log; no capsule) | primary action (running it *is* the record) |
| record | `record action` | `--profile NAME --name ACTION [--payload FILE] -- COMMAND [ARG...]`<br>`--profile NAME --name ACTION --approval FILE -- COMMAND [ARG...]` | Run a consequential action behind the profile's check plugin: the installed check answers allow, refuse or ask_human, its answer is sealed, and COMMAND runs only on allow. refuse (exit 8) runs nothing; ask_human (exit 7) runs nothing until a person answers with `record answer`, and then only the same command with --approval. With no check plugin installed the command runs and the record says no check ran. | (the check's answer, and the action's record that cites it; both sealed by the verb, plus a claim when a person's approval is used) | primary action (running it *is* the record) |
| record | `record answer` | `--profile NAME --check FILE (--allow \| --refuse) --reason TEXT --out FILE` | A person (never the agent) answers a held ask_human check: seals the answer and writes the record file the agent passes as --approval. | (the person's answer, sealed by the verb) | primary action (running it *is* the record) |
| ask | `commitment find` | `--file FILE --node-key HEX --offline` | Before asking a party for evidence, check the commitment file the operator or the party gave you, which says how to ask it. --node-key is the key you already hold for that party, never one read from the commitment; go on only when the verdict is VERIFIED. Keep --offline: without it the command sends a request to the party. | (no capsule — finding and checking a commitment is a read) | not consequential — no capsule |
| ask | `mailbox ask` | `--commitment FILE --node-key HEX --request FILE` | Ask the party for evidence: publish the request file's exact bytes to the relays its commitment names. The events are not encrypted. Show the request file and the relays (and any --relay-map) to a person and wait for their yes; the same yes covers `mailbox poll` for this request, which sends those relays the request event id. | (the command seals none; the `record action` around it records the send) | run it behind `record action` |
| ask | `mailbox poll` | `--commitment FILE --node-key HEX --request FILE --request-event ID --output FILE` | Collect the answer to a request you published. Go on only when this run's result says status answered and outcome envelope, and use the file it names; other_replies there must be compared, never ignored. | (no capsule — reading the answer is local inspection) | not consequential — no capsule |
| ask | `mailbox inbox` | `--mailbox-key FILE --nostr-relay URL --out-dir DIR` | When you are the party being asked, read the requests addressed to your mailbox; this sends the relay your mailbox public key, so name the relay to a person first. Each answer is produced by whatever keeps your log; this skill has no command that composes one. | (no capsule — reading requests is local inspection) | not consequential — no capsule |
| ask | `mailbox reply` | `--mailbox-key FILE --event FILE --reply FILE` | Send a signed answer or refusal your log's keeper wrote, back to the relay the request came from. The events are not encrypted. Show the reply file and that relay (and any --relay-map) to a person and wait for their yes first. | (the command seals none; the `record action` around it records the send) | run it behind `record action` |
| ask | `countersign request` | `--profile NAME --service URL --bundle FILE --window LABEL --out FILE` | Ask a countersigning service the operator named to sign over a bundle that carries no disclosures (one `bundle` wrote). The request carries the bundle, the window label, the profile's log id, its public key and a signature. Show the bundle file, the window and the service URL to a person and wait for their yes first. | (the command seals none; the `record action` around it records the send) | run it behind `record action` |
| verify | `verify` | `--profile NAME`<br>`--capsule FILE` | Confirm a Capsule's identity, signature, trust and bound artifacts before treating it as authentic — including a record another verb in this same run just fetched with `get --raw`, or a bare capsule another implementation sealed (its shape is read from the file and named in the output). | (no capsule — checking a bundle is local validation, not a consequential action) | not consequential — no capsule |
| verify | `countersign verify` | `--profile NAME --directory FILE BUNDLE` | Check every countersignature on a bundle, against a countersigner directory the operator trusts, before saying anyone countersigned it; read the named signer's own result, since a bundle with no countersignature also exits 0. | (no capsule — checking a bundle is local validation) | not consequential — no capsule |
| show | `cll list` | `--profile NAME`<br>`--profile NAME --after N --through N --limit N` | Read the profile's checkpointed log in sequence order — to find an entry, to page through a range, or to confirm an append landed. | (no capsule — reading the log is local inspection, not a consequential action) | not consequential — no capsule |
| show | `get` | `--profile NAME --capsule-id ID`<br>`--profile NAME --capsule-id ID --raw --output FILE` | Read an existing artifact SDK record by capsule_id — plain for inspection, --raw when the exact bytes must be handed to verify. | (no capsule — reading a record is local inspection, not a consequential action) | not consequential — no capsule |
| show | `bundle` | `--profile NAME --root CAPSULE_ID --out FILE` | Build an Evidence Bundle that carries no originals, for a countersignature or a check by someone else. Needs a checkpoint that covers the record. | (no capsule — writing a local file from the log) | not consequential — no capsule |
| show | `disclose` | `--profile NAME --root CAPSULE_ID --out FILE` | Build an Evidence Bundle that carries the disclosed originals, to hand to someone else. Say what it discloses and wait for a person's yes before it leaves the machine. Needs a checkpoint that covers the record. | (a disclosure Capsule appended to the log, sealed by the verb) | primary action (running it *is* the record) |

**Record from a program.** A program or agent that does not run
`capsulectl` can use the local seal and verify HTTP endpoint, capsule-emit's
[examples/seal-server](https://github.com/action-state-group/capsule-emit/tree/main/examples/seal-server):
save its `seal_server.py`, `pip install capsule-emit fastapi uvicorn`, then
`CAPSULE_WITNESS=off python seal_server.py` (127.0.0.1:8042, no
authentication; without that variable a configured witness receives
checkpoint digests). `POST /seal` with JSON `action`,
`operator`, `developer`, `input` and `output` returns a `capsule_id`; add
`confirms` (the first id) and `effect_status` `confirmed` to record the
outcome. `GET /verify?id=CAPSULE_ID` returns `ok` and its `findings`. These
records go to the server's own ledger, not to a `capsulectl` profile's log.

**Ask.** [references/capsule-cli.md](references/capsule-cli.md#ask) walks one
round: the request file, the send, the answer and how to check it. Run each
command that sends something through `record action`, so the send is
recorded, and give `--payload` the file it sends, so the record binds those
exact bytes:
`capsulectl record action --profile NAME --name evidence.ask --payload request.json -- capsulectl mailbox ask ... --request request.json`.

**Plugins.** `capsulectl plugin ls` lists the installed ones. A plugin adds
its own commands and ships its own skill: read that skill before you call
them. Check is such an extension. Run a consequential action through
`record action`: it runs the installed check if there is one and records the answer and the action.

**Expert verbs.** `contract validate`, `contract diff`, `discover`, `plugin ls` are verbs of this file too, but are
not taught here: read [references/expert.md](references/expert.md), which
keeps each one's instructions, before you call one. The guardrails above bind
them as they bind the four.

## Capsule emission

**Capsules are for consequential actions only** (see Evidence policy
under Guardrails, above). A capsule is never manufactured for `verify`
or any other local validation — reading, checking, validating or opening
something is not a consequential action, and this skill produces no capsule
for it. The How column above says which mechanism applies to each verb:

- **primary action** — the verb's entire job already is creating or persisting
  a capsule (`publish`, `cll append`, `cll checkpoint create`, `record action`, `record answer`, `disclose`). Running it
  satisfies the invariant by itself; nothing wraps it.
- **behind `record action`** — `mailbox ask`, `mailbox reply`, `countersign request`: each sends something off the machine and
  seals nothing itself, so run it as `capsulectl record action --profile NAME
  --name ACTION --payload FILE -- capsulectl <command> ...`, FILE being the
  file sent.
- **not consequential** — `commitment find`, `mailbox poll`, `mailbox inbox`, `verify`, `countersign verify`, `cll list`, `get`, `bundle`: each runs, and that is the end of it —
  **no wrapper seal, no synthetic evidence record.**

The expert verbs follow the same policy; [references/expert.md](references/expert.md)
says how each one does.

See [references/capsule-cli.md](references/capsule-cli.md) for the `publish`/
`cll append` request shape and the Chain/Relation fields, and for the bare
`capsulectl seal` command this skill does not use (it exists for a skill
whose verb surface actually needs it — this one does not).

## Exercise this skill

[scripts/run-scripted-demo.sh](scripts/run-scripted-demo.sh) runs the record,
verify and show commands and the expert verbs against a throwaway sqlite
profile in a temp directory, checking that each consequential action leaves a
capsule that verifies and that a read leaves none. It runs no ask command,
`countersign verify` or `record answer`: those need another party, a relay,
a service or a person. It never touches a real profile or a real CLL. It is a
contributor check, run after any change to the verb surface or the emission
mechanism: it builds `capsulectl` from a source checkout, so it needs Go
and this repository. Using the skill needs neither: install a release binary
and this skill from the same tag (the repository README, "Agent skill").

## Reference

- [Expert verbs](references/expert.md) — the verbs this skill may call
  but does not teach, each with its instructions.
- [Capsule CLI contract](references/capsule-cli.md) — the full command
  reference this skill is built against.
- [skills/SKILL-SPEC.md](https://github.com/action-state-group/capsule-cli/blob/main/skills/SKILL-SPEC.md) — the spec format this skill's
  `spec.yaml` is written against, and the regeneration contract that
  keeps this file and `AGENTS.md` byte-identical to what it renders.
