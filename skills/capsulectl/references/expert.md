# Expert verbs

The capsulectl skill ([SKILL.md](../SKILL.md); [AGENTS.md](../AGENTS.md) for
Codex) teaches four verbs: record, ask, verify and show. The verbs here
sit outside the four; their instructions are kept as they were taught before.
The skill's guardrails bind them, and its approval points still stop you
before the actions they name. This file is generated from `spec.yaml`
(`expert_verbs`); never edit it by hand.

| Command | Args | When | Emits | How |
|---|---|---|---|---|
| `contract validate` | `FILE --schema PATH_OR_URL`<br>`FILE --schema PATH_OR_URL --json` | Check a caller-supplied document against a JSON Schema before accepting, forwarding or acting on it. `contract validate` uses no built-in schema; --schema always names the caller's. | (no capsule — this is the local validation the evidence policy names explicitly) | not consequential — no capsule |
| `contract diff` | `A B`<br>`A B --schema PATH_OR_URL --json` | Before adopting a new version of an Evidence Contract, see whether the change is breaking (evidence that satisfied A may not satisfy B, or a claim against A no longer names a requirement of B) and why. Exit 1 means breaking; results evaluated against A must be re-evaluated. | (no capsule — comparing two local files is a check, not a consequential action) | not consequential — no capsule |
| `discover` | `--profile NAME --scope FILE --seal-output FILE`<br>`--profile NAME --scope FILE --effects --seal-output FILE`<br>`--profile NAME --scope FILE --format table\|json --seal-output FILE` | Build a read-only inventory of OTel/MCP/gateway/CI/repo config (or, with --effects, an effect-boundary map) strictly within the roots an operator named in --scope. Never invents a scope; refuses to run without one. | discover-scan/v1 (plain) or discover-effects-scan/v1 (--effects) | self-sealing (`--seal-output`) |
| `plugin ls` | _(none)_ | List trusted, handshake-valid capsulectl-* plugins discovered on the trusted plugin roots before invoking one by name. When a command says a plugin is not installed, stop and show the user the exact command it prints (such as `capsulectl plugin install ./<plugin file>`); never run `plugin install` or `plugin remove` yourself. | (no capsule — listing what is discovered is local inspection, not a consequential action) | not consequential — no capsule |

## Capsule emission

The skill's evidence policy applies here as it does to the four verbs:

- **self-sealing** — the verb has its own `--seal-output` flag (`discover`,
  mandated by the binary itself). Nothing further is needed.
- **not consequential** — `contract validate`, `contract diff`, `plugin ls`: each runs, and that is the end of it —
  **no wrapper seal, no synthetic evidence record.**

[capsule-cli.md](capsule-cli.md) gives the full contract of the commands it
documents, with their output and exit codes; `capsulectl <command> --help`
gives every flag of each.
