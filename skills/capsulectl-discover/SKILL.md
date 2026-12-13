---
name: capsulectl-discover
description: Run the capsulectl discover plugin: a read-only inventory of config inside the roots an operator named in a scope file, never to widen that scope.
---

# capsulectl-discover

This skill covers the commands of the `capsulectl-discover` plugin, not of the base `capsulectl`. The plugin is installed by the operator, never by you: when `capsulectl plugin ls` does not list it, or a command here is unknown, stop and show the user the command to run (`capsulectl plugin install ./capsulectl-discover`). The base skill, [capsulectl](../capsulectl/SKILL.md), says how to record, ask, verify and show; its guardrails bind this skill too, except that its list of the verbs it may call does not cover this skill's: the commands in the table below, and the may line, are this skill's own.

## Guardrails

**May:**

- run `discover` against a scope file supplied by the operator

**Must never:**

- create or modify a scope file, Evidence Contract, or licence
- transmit data off-machine without first showing exactly what will be transmitted

**Approval points:**

- Stop and ask a human before `discover` traverses a root not already authorized by the scope file.

**Evidence policy:**

Every consequential action taken by this skill must produce an evidence record. If evidence generation fails, report `evidence unavailable`, stop before the next consequential action, and do not infer that the underlying action failed to occur.

## Commands

| Verb | Command | Args | When | Emits | How |
|---|---|---|---|---|---|
| record | `discover` | `--profile NAME --scope FILE --seal-output FILE`<br>`--profile NAME --scope FILE --effects --seal-output FILE`<br>`--profile NAME --scope FILE --format table\|json --seal-output FILE` | Build a read-only inventory of OTel/MCP/gateway/CI/repo config (or, with --effects, an effect-boundary map) strictly within the roots an operator named in --scope. Never invents a scope; refuses to run without one. | discover-scan/v1 (plain) or discover-effects-scan/v1 (--effects) | self-sealing (`--seal-output`) |

## Capsule emission

- **self-sealing** — the verb has its own `--seal-output` flag (`discover`,
  mandated by the binary itself). Nothing further is needed.

## Reference

- [skills/SKILL-SPEC.md](https://github.com/action-state-group/capsule-cli/blob/main/skills/SKILL-SPEC.md) — the spec format this skill's `spec.yaml` is written against, and the regeneration contract that keeps this file and `AGENTS.md` byte-identical to what it renders.
