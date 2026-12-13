# contract, discover and map plugins

`contractplugin/` holds the code of three plugins: `capsulectl contract
validate|diff`, `capsulectl discover` and `capsulectl map`. They are not base
commands. Build them with `go build ./cmd/capsulectl-contract` (and `-discover`,
`-map`) or take the release's files, and install each with `capsulectl plugin
install ./capsulectl-<name>`; without the plugin the command is unknown. The
reference below moved here from the base skill's `references/capsule-cli.md`.

## `contract validate`

```sh
capsulectl contract validate FILE --schema PATH_OR_URL
capsulectl contract validate FILE --schema PATH_OR_URL --json
```

Validates FILE (JSON) against `--schema` (a JSON Schema, given as a path or an
`http(s)` URL) — `contract validate` uses no built-in schema; `--schema` always
names the caller's. Default output is human-readable (`FILE: valid` or
`FILE: INVALID` plus one line per issue); `--json` instead emits a
`capsule-cli-result/v1` report with `file`, `schema`, `valid` and a
structured `issues[]` (each `{path, message}`, `path` a JSON Pointer,
`<root>` for the document itself). Exit code 1 on an invalid document
(`ErrSchemaInvalid`), not a crash — treat exit 1 with a populated `issues[]`
as the validator working correctly, not as an operational failure.

## `contract diff`

```sh
capsulectl contract diff A B
capsulectl contract diff A B --schema PATH_OR_URL --json
```

Classifies every change from Evidence Contract A to B as `breaking` or
`non_breaking`, each with a `kind` (`requirement_added`, `requirement_removed`,
`requirement_reid`, `tightened`, `loosened`, `changed`, `editorial`,
`version_changed`, `version_reused`, `contract_id_changed`,
`requirements_reordered`) and a reason. A change is non-breaking only when
evidence that satisfied A still satisfies B and every claim against A still
names a requirement of B; a field with no rule is breaking. Both contracts are
named by `<id>@<version>` and the SHA-256 of their RFC 8785 (JCS) bytes --
how a result names the exact contract it was evaluated against. Both are
validated first: against the Evidence Contract v0 schema embedded in
capsulectl (a byte-for-byte copy of capsule-engine's), or against `--schema`
when given. Unlike `contract validate`, which always takes `--schema`, `contract
diff` needs a schema to be safe: an invalid input is refused, never diffed.
Exit 0: identical or non-breaking; 1: breaking; 2: an input is unreadable or
invalid.

## `discover`

```sh
capsulectl discover --profile NAME --scope SCOPE.yaml --seal-output SCAN.json
capsulectl discover --profile NAME --scope SCOPE.yaml --effects --seal-output EFFECTS.json
capsulectl discover --profile NAME --scope SCOPE.yaml --format json --seal-output SCAN.json
```

Read-only inventory of OTel/MCP/gateway/CI/repo config. `--scope` is
**required** and operator-authored (a YAML file with a `roots: []` list, plus
an optional `deny: []` of extra exclusions on top of the built-in credential
deny-list); discover refuses to guess which directories it may read and
never invents a default. `--seal-output` is likewise **required** — a scan
always seals a capsule of exactly what it scanned (see `emits` below) —
because this verb is `self-sealing` and needs no wrapping.

Every scanned path is classified into a disposition: `scanned` (an
allow-listed config file, opened and digested — never its raw content),
`excluded_secret` (matched the built-in or scope-supplied deny pattern,
never opened), `excluded_symlink` (its resolved target is unresolvable or
escapes the scope root), or `present_not_read` (path and size recorded, bytes
never touched). Plain mode seals the full file list
(`{root, path, kind, disposition, digest_alg, digest, size_bytes, reason}`
per row) as `discover-scan/v1`. `--effects` instead extracts small, named
structural facts from already-scanned, already-allow-listed config content —
an MCP tool name, a `METHOD path` pair, a bus topic name, each tagged
`effect` or `observation` — and seals that list as `discover-effects-scan/v1`;
this is narrower than "digests of config": named structural facts about
config, never a secret's bytes, never a whole file's contents.
