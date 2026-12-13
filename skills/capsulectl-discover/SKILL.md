---
name: capsulectl-discover
description: Run the capsulectl discover plugin: a read-only inventory of config inside the roots an operator named in a scope file — never to widen that scope.
---

# capsulectl-discover

`discover` is a command of the `discover` plugin, not of the base `capsulectl`.
Install the plugin first (`capsulectl plugin install ./capsulectl-discover`;
`capsulectl plugin ls` shows what is installed). The base skill,
[capsulectl](../capsulectl/SKILL.md), carries every other guardrail and the
evidence policy; they bind this skill too.

## Guardrails

These two lines are human-ruled and moved here word for word from the base
skill (the PM ruling on
[capsule-cli#742](https://github.com/action-state-group/capsule-cli/pull/742#issuecomment-7494394770)).
Do not reword them.

**May:**

- run `discover` against a scope file supplied by the operator

**Approval points:**

- Stop and ask a human before `discover` traverses a root not already authorized by the scope file.

## The verb

`capsulectl discover --profile NAME --scope FILE --seal-output FILE`
(add `--effects` for an effect-boundary map, `--format table|json` for the
output form). It builds a read-only inventory of OTel/MCP/gateway/CI/repo
config strictly within the roots the operator named in `--scope`, refuses to
run without one, and seals what it scanned as `discover-scan/v1` (or
`discover-effects-scan/v1` with `--effects`) at `--seal-output`. A scan that
cannot be sealed fails: report `evidence unavailable` and stop.
