# capsule-cli

## This repository has moved

The code here now lives in two other repositories:

- the `capsulectl` core is in [capsule-evidence](https://github.com/action-state-group/capsule-evidence/tree/main/capsulectl);
- the plugins released here are developed and released in [actionstate](https://github.com/action-state-group/actionstate):
  `contract`, `discover`, `map` and `settlement` under [`deal/go`](https://github.com/action-state-group/actionstate/tree/main/deal/go),
  `judge` and `calibration` under [`judge/go`](https://github.com/action-state-group/actionstate/tree/main/judge/go),
  `presentation` and `result` under [`internal/plugin`](https://github.com/action-state-group/actionstate/tree/main/internal/plugin).

Get new plugin releases from [actionstate's releases](https://github.com/action-state-group/actionstate/releases)
(tags `actionstate/vX.Y.Z`). The plugin releases published [here](https://github.com/action-state-group/capsule-cli/releases) stay downloadable, and the plugin steps below are for those. For a newer plugin release, follow its own release notes, which name the `capsulectl` version it needs.
File new issues
in [capsule-evidence](https://github.com/action-state-group/capsule-evidence/issues) for the core
and in [actionstate](https://github.com/action-state-group/actionstate/issues) for everything else.

`capsulectl` is a command-line tool that seals a record of an agent action as a
capsule, appends it to a local signed log, cuts checkpoints of that log, and
checks both again. It is for people who want capsules from a shell, a CI job
or cron without writing code. The format is specified by
[agent-action-capsule](https://github.com/action-state-group/agent-action-capsule)
(see also [agentactioncapsule.org](https://agentactioncapsule.org)).

It wraps `capsule-evidence/go`, its optional artifact SDK and
`checkpointed-local-log/go`. Plugins extend it: the first-party ones, the book
plugin (an evidence book) and the deal plugin (a deal store), build and release
from their own repositories ([docs/PLUGINS.md](docs/PLUGINS.md)). The core
builds without either. Applications import the libraries, not this CLI: the core is the
[capsule-evidence `capsulectl` module](https://github.com/action-state-group/capsule-evidence/tree/main/capsulectl)
(`capsule-evidence/capsulectl/cli`, the plugins' host package, with no
compatibility promise before v1), which this repository imports and does not
copy. This repository is a command-line tool, not an SDK. No
application-specific (investigation/evaluation) semantics, database migration
tools, selective disclosure, or implicit login/default profile are included.

## Install

Install `capsulectl` from the [capsule-evidence GitHub Releases](https://github.com/action-state-group/capsule-evidence/releases)
page: the release tagged `capsulectl/vX.Y.Z` (for capsule-cli `v0.1.21`, `capsulectl/v0.1.22`). Plugins are built for that
core. A capsule-cli release attaches the plugins only, no core. Releases up to `v0.1.19` also attached a `capsulectl`
binary that reports capsule-cli's own release version; the `v0.1.19` plugins refuse it.
Check the download against the release's `SHA256SUMS`, and install it. `V` is the capsulectl version the plugins you
install were built for (their release notes name it). OS/ARCH is `linux/amd64`, `linux/arm64` or `darwin/arm64`.
The commands need `curl` and `ca-certificates` (a bare `debian:stable-slim`
has neither; `apt-get install -y curl ca-certificates` adds them).

```bash
V=v0.1.22; OS=linux; ARCH=amd64
base=https://github.com/action-state-group/capsule-evidence/releases/download/capsulectl/$V
curl -fsSL -O "$base/capsulectl-$V-$OS-$ARCH" -O "$base/SHA256SUMS"
sha256sum --ignore-missing -c SHA256SUMS   # macOS: shasum -a 256 --ignore-missing -c SHA256SUMS
sudo install -m 0755 "capsulectl-$V-$OS-$ARCH" /usr/local/bin/capsulectl
capsulectl --version                        # capsulectl vX.Y.Z (commit <40-hex commit>)
```

`SHA256SUMS` comes with the release itself, so on its own it catches a damaged
download, not a replaced one. To check where the binary was built, verify its
build attestation: [Verifying a release](#verifying-a-release-and-installing-plugins).
Without `sudo`, install into a directory you own:
`mkdir -p ~/.local/bin && install -m 0755 "capsulectl-$V-$OS-$ARCH" ~/.local/bin/capsulectl`
and put `~/.local/bin` on your `PATH`.

## Quickstart (no database server)

A SQLite profile keeps everything in one local file. These commands, run in
an empty directory after [Install](#install), are the ones from a release check
of the `v0.1.3` linux/amd64 binary on a clean `debian:stable-slim` container
(outputs below with keys, IDs and the checkpoint statement elided). Paths are
relative to the directory you run them in.

```bash
mkdir demo && cd demo
PRODUCER_KEY=$(capsulectl key generate --output producer.seed | sed -n 's/.*"public_key":"\([0-9a-f]*\)".*/\1/p')
CHECKPOINT_KEY=$(capsulectl key generate --output checkpoint.seed | sed -n 's/.*"public_key":"\([0-9a-f]*\)".*/\1/p')
capsulectl profile create --name demo --type sqlite --sqlite-path "$PWD/capsules.db" \
  --namespace demo --log-id demo-log \
  --signing-key-file "$PWD/producer.seed" --trusted-key "$PRODUCER_KEY" \
  --checkpoint-signing-key-file "$PWD/checkpoint.seed" --checkpoint-trusted-key "$CHECKPOINT_KEY"
capsulectl store init --profile demo
cat > request.json <<'JSON'
{"spec_version":"capsule-seal-request/v1","capsule":{"ActionID":"demo-1","ActionType":"fyi","Operator":"example-operator","Developer":"example-developer","Timestamp":"2026-09-27T12:00:00Z"},"payload":{"case":1}}
JSON
capsulectl seal --profile demo --request request.json --output artifact.json
capsulectl cll append --profile demo --capsule artifact.json
capsulectl cll checkpoint create --profile demo
capsulectl verify --profile demo --capsule artifact.json
capsulectl verify --profile demo
```

The last five commands print:

```console
{"artifact":"artifact.json","capsule_id":"<capsule-id>","spec_version":"capsule-cli-result/v1","voice":"silent"}
{"capsule_id":"<capsule-id>","log_id":"demo-log","sequence":1,"spec_version":"capsule-cli-result/v1","voice":"silent"}
{"checkpoint":1,"indexed_sequence":1,"log_id":"demo-log","spec_version":"capsule-cli-result/v1","statement":"<base64 checkpoint>","voice":"silent"}
{"artifacts":{"payload":{"State":"present","Bound":true,"Verified":true}},"business_truth":"not_performed","capsule_identity":"passed","cll_inclusion":"not_performed","missing_originals":null,"producer_signature_and_trust":"passed","shape":"artifact-record","spec_version":"capsule-cli-result/v1","voice":"report","say":"Checked: unchanged since it was locked."}
{"business_truth":"not_performed","checkpoint":"not_performed: see `capsulectl cll verify`","could_not_check":[],"entries":1,"failed":[],"log_id":"demo-log","records_passed":1,"spec_version":"capsule-cli-result/v1","store_checks":"passed","voice":"report","say":"Checked: unchanged since it was locked."}
```

`key generate` prints each seed's public key; the commands above pass it to
`--trusted-key` / `--checkpoint-trusted-key`. The first `verify` checks the
sealed capsule against the profile's trusted producer key; the second checks
every record in the store. For MySQL see [Profile setup](#profile-setup).

### JSONL: a directory and its evidence book

A JSONL profile keeps its artifacts in `artifacts.jsonl` and its one log in
`book/`, the profile's evidence book; it also names the `--operator` the book
writes into every record. The evidence book is the book plugin's, so this needs that plugin installed
(see [Verifying a release, and installing plugins](#verifying-a-release-and-installing-plugins));
without it, `store init` says so. Outputs have keys, IDs and the statement elided:

```console
$ capsulectl profile create --name demo-jsonl --type jsonl --jsonl-path "$PWD/store" \
    --namespace demo --log-id demo-log --log book --operator example-operator \
    --signing-key-file "$PWD/producer.seed" --trusted-key "$PRODUCER_KEY" \
    --checkpoint-signing-key-file "$PWD/checkpoint.seed" --checkpoint-trusted-key "$CHECKPOINT_KEY"
{"profile":"demo-jsonl","spec_version":"capsule-cli-result/v1","status":"saved","voice":"silent"}
$ capsulectl store init --profile demo-jsonl
{"log_id":"demo-log","spec_version":"capsule-cli-result/v1","status":"initialized","voice":"silent"}
$ capsulectl seal --profile demo-jsonl --request request.json --output artifact.json
{"artifact":"artifact.json","capsule_id":"<capsule-id>","spec_version":"capsule-cli-result/v1","voice":"silent"}
$ capsulectl cll append --profile demo-jsonl --capsule artifact.json
{"capsule_id":"<capsule-id>","log_id":"demo-log","sequence":1,"spec_version":"capsule-cli-result/v1","voice":"silent"}
$ capsulectl cll list --profile demo-jsonl
{"entries":[{"appended_at":"<time>","capsule_carried":true,"capsule_id":"<capsule-id>","record_id":"<book-record-id>","record_type":"published_capsule","sequence":1}],"log_id":"demo-log","next_after":1,"spec_version":"capsule-cli-result/v1","voice":"silent"}
$ capsulectl cll checkpoint create --profile demo-jsonl
{"checkpoint":4,"indexed_sequence":3,"log_id":"demo-log","spec_version":"capsule-cli-result/v1","statement":"<base64 checkpoint>","voice":"silent"}
$ ls store store/book
store:
artifacts.jsonl  book

store/book:
log.jsonl  payloads  records
```

The keys, `request.json` and the shell variables are the ones from the quickstart above; run these in the same `demo` directory. The
checkpoint covers three log entries (`indexed_sequence`: the published capsule
plus the two index roots the book commits before checkpointing); `checkpoint`
is the MMR size over those three entries, 4, the value
`cll checkpoint status --checkpoint` takes. `cll list` shows only entries that
record a capsule unless given `--all`. A JSONL store
made by an earlier capsulectl, with its log in `cll.jsonl`, is refused until it
is migrated: give its profile an operator, then move the log into the book under
a new log id (checked the same way against a store written by the previous
release):

```console
$ capsulectl profile update --profile demo --operator example-operator
$ capsulectl book migrate --profile demo --log-id <new-log-id>
{"backfilled":1,"log_id":"<new-log-id>","migration_record_id":"<record-id>","retired_log_id":"demo-log","spec_version":"capsule-cli-result/v1","voice":"silent"}
```

## Agent skill (Claude Code and Codex)

`skills/capsulectl/` is one skill in two renderings with the same content:
`SKILL.md` for Claude Code and `AGENTS.md` for Codex, both generated from
`spec.yaml` (see [skills/SKILL-SPEC.md](skills/SKILL-SPEC.md)). The skill calls
an installed `capsulectl`; it does not install one. Take the skill from the same
tag as your binary, so that every verb it lists exists in that binary
(`capsulectl <verb> --help` confirms one).

```bash
V=$(capsulectl --version | cut -d' ' -f2)   # the same tag as the binary you installed
git clone --depth 1 --branch "capsulectl/$V" https://github.com/action-state-group/capsule-evidence.git

# Claude Code: a personal skill (or .claude/skills/ inside one project)
mkdir -p ~/.claude/skills && cp -r capsule-evidence/capsulectl/skills/capsulectl ~/.claude/skills/

# Codex: copy the directory into the project, then point the project's
# AGENTS.md at it (this appends; it never overwrites an existing AGENTS.md)
cp -r capsule-evidence/capsulectl/skills/capsulectl /path/to/project/capsulectl-skill
echo 'Before calling capsulectl, read and follow capsulectl-skill/AGENTS.md.' >> /path/to/project/AGENTS.md
```

The skill teaches four verbs: record (`publish`, `cll append`,
`cll checkpoint create`, `record action`, `record answer`), ask
(`commitment find`, `mailbox ask`/`poll`/`inbox`/`reply`,
`countersign request`), verify (`verify`, `countersign verify`) and show
(`cll list`, `get`, `bundle`, `disclose`). A program that does not run
`capsulectl` can record through a local seal and verify server the skill points
at. Check is an extension an installed plugin adds, with its own skill.
`plugin ls` is an expert verb, kept with its instructions in
`references/expert.md`; `contract`, `discover`, `map`, `judge`, `calibration`, `result` and
`settlement` are plugins, and `discover` has its own skill, `skills/capsulectl-discover/`. Commands that
use a profile's artifact store or log need the profile and an initialized store
first. Setting them up, `store init` included, is the operator's step, not the
skill's; the [Quickstart](#quickstart-no-database-server) above shows it. The
skill never writes a scope file or a schema for you: the `discover --scope` and
`contract validate --schema` plugin commands always name files you supply.

The two renderings, and `references/expert.md`, are generated, never edited
by hand. `cmd/skillgen`, the repository's second binary, validates
`skills/capsulectl/spec.yaml` against
[`schemas/skill-spec-v0.json`](schemas/skill-spec-v0.json) and writes the
three files: run `go run ./cmd/skillgen` from the repository root after editing the
spec, or `go run ./cmd/skillgen --check` to fail when the files on disk differ
from what the spec renders. A test (`TestCapsulectlSkillMatchesItsSpec`) runs
that comparison in CI. The format is described in
[skills/SKILL-SPEC.md](skills/SKILL-SPEC.md). The deal skill is the deal
plugin's and lives with it (capsule-cli#326).

`skills/capsulectl/scripts/run-scripted-demo.sh` is a contributor check, not an
install step: it builds `capsulectl` from a source checkout, so it needs Go and
this repository, and you do not need it to use the skill.

## Verifying a release, and installing plugins

The commands in this section check the `capsulectl` core you install per [Install](#install): the binary, its
`capsulectl-$V.sigstore.json` bundle and `SHA256SUMS` from the capsule-evidence release
[`capsulectl/v0.1.22`](https://github.com/action-state-group/capsule-evidence/releases/tag/capsulectl/v0.1.22) (for capsule-cli `v0.1.21`).
The description below of capsule-cli's own release files (the plugin files, their bundle and `SHA256SUMS`; releases up to
`v0.1.19` also a `capsulectl` binary) holds for those files.

Each `v*` tag publishes the capsulectl plugins for linux/amd64, linux/arm64 and
darwin/arm64 on the repository's
[GitHub Releases](https://github.com/action-state-group/capsule-cli/releases)
page, with a `SHA256SUMS` file. The release GitHub marks "Latest" is the current
one. Releases are numbered `vX.Y.Z` from `v0.1.1` on. A tag with a hyphen is a
pre-release; every release up to `v0.1.0-rc54` was one, and there is no final
`v0.1.0` (the next release after `v0.1.0-rc54` is `v0.1.1`). Read the release's
section of [CHANGELOG.md](CHANGELOG.md) before upgrading: some releases cannot
be undone on an existing store.

Releases after `v0.1.0-rc2` also carry a GitHub build provenance attestation
for each binary (Sigstore, keyless: there is no release key to hold or
leak). It shows the file was built by this repository's release workflow
from the tagged commit; checking it means trusting GitHub's build attestation
for this repository. `v0.1.0-rc2` and earlier have `SHA256SUMS` only.

Releases from `v0.1.0-rc4` on also publish the attestation bundle itself,
`capsulectl-$V.sigstore.json` (one file covering every binary, listed in
`SHA256SUMS`). Checking a binary against that file needs **no GitHub account
and no sign-in**:

```bash
gh attestation verify "capsulectl-$V-$OS-$ARCH" --bundle "capsulectl-$V.sigstore.json" \
  --repo action-state-group/capsule-evidence \
  --signer-workflow action-state-group/capsule-evidence/.github/workflows/capsulectl-release.yml
```

That reaches Sigstore's public trust root over the network (no account). To
check with no network at all, fetch the root once with
`gh attestation trusted-root > trusted_root.jsonl` (no account either) and add
`--custom-trusted-root trusted_root.jsonl`. Take the root from Sigstore this
way, never from a release: a root shipped next to the files it vouches for
proves nothing. Without `--bundle`, `gh attestation verify` looks the
attestation up on GitHub, which needs `gh` signed in.

Which check applies (`gh auth status` tells signed in from not):

`gh attestation` first shipped in GitHub CLI v2.49.0; an older `gh` (Ubuntu
24.04's packaged `gh` is 2.45) has no `attestation` command, so read it as
"not installed" below, or install a current `gh` from
[cli.github.com](https://cli.github.com).

| `gh` | What to run |
|---|---|
| not installed, or older than v2.49.0 | Compare your binary with `SHA256SUMS`. `SHA256SUMS` comes from the release itself, so it catches a damaged download, not a replaced one. |
| installed, not signed in | Never sign in for this. Use `--bundle` (`v0.1.0-rc4` and later); for `v0.1.0-rc3`, the SHA-256 is the only check. |
| installed and signed in | `--bundle` (preferred, same as above), or without it: `gh attestation verify capsulectl-$V-$OS-$ARCH --repo action-state-group/capsule-evidence --signer-workflow action-state-group/capsule-evidence/.github/workflows/capsulectl-release.yml` |

An install report should say which check was used, for example "provenance
checked: attestation verified; checksum matched" or "provenance not checked:
gh not signed in; checksum matched".

Provenance proves a binary was built by the release workflow, not that the
project meant to release it. What does limit that, and what none of these
checks does (telling you this is the right repository), is in
[docs/RELEASE-TRANSPARENCY.md](docs/RELEASE-TRANSPARENCY.md).

The binaries are static (`CGO_ENABLED=0`; SQLite is the pure-Go
`modernc.org/sqlite`), so they need no system libraries.

Set `V` to the current release, then download, check and install it as
[Install](#install) shows. For a check that does not come from the release's
own files, verify the binary against the attestation bundle with
`gh attestation verify --bundle`; the bundle covers every platform's binary.
What it trusts is Sigstore's public trust root and the repository and workflow
named in the command, not the place you downloaded the bundle from.

```bash
V=v0.1.22; OS=linux; ARCH=amd64
base=https://github.com/action-state-group/capsule-evidence/releases/download/capsulectl/$V
curl -fsSL -O "$base/capsulectl-$V-$OS-$ARCH" -O "$base/capsulectl-$V.sigstore.json" -O "$base/SHA256SUMS"
sha256sum --ignore-missing -c SHA256SUMS   # macOS: shasum -a 256 --ignore-missing -c SHA256SUMS
# provenance, with no GitHub account (skip if gh is not installed; see the table above):
gh attestation verify "capsulectl-$V-$OS-$ARCH" --bundle "capsulectl-$V.sigstore.json" \
  --repo action-state-group/capsule-evidence \
  --signer-workflow action-state-group/capsule-evidence/.github/workflows/capsulectl-release.yml
sudo install -m 0755 "capsulectl-$V-$OS-$ARCH" /usr/local/bin/capsulectl
capsulectl --version                        # capsulectl vX.Y.Z (commit <40-hex commit>)
```

The block above checks the capsule-evidence core from [Install](#install). A plugin file of a capsule-cli release is
checked the same way against that release's own bundle, with `--repo action-state-group/capsule-cli` and
`--signer-workflow action-state-group/capsule-cli/.github/workflows/release.yml`.

Writing to `/usr/local/bin` needs `sudo`. Without it, install into a directory
you own and put that directory on your `PATH`:

```bash
mkdir -p ~/.local/bin && install -m 0755 "capsulectl-$V-$OS-$ARCH" ~/.local/bin/capsulectl
export PATH="$HOME/.local/bin:$PATH"   # add this line to ~/.bashrc or ~/.zshrc to keep it
```

The evidence book and the deal store are plugins, released apart from the core
(see [docs/PLUGINS.md](docs/PLUGINS.md)). A plugin release is built for one
capsulectl release; one release may carry several plugins, and files a plugin
reads beside its launcher, which its release notes name. Download the plugin
files built for this capsulectl release, check them as you checked the binary
(`sha256sum --ignore-missing -c SHA256SUMS`, since a release's list also names
other platforms' files, and `gh attestation verify` against the plugin's own
repository), then install each launcher:

```bash
# PLUGIN, PV: a plugin's name and its release built for $V.
capsulectl plugin install ./capsulectl-$PLUGIN-$PV-$OS-$ARCH   # the plugin's verbs appear under capsulectl $PLUGIN ...
```

Install runs the plugin's handshake, checks it is built for this capsulectl
release, and puts it in `~/.local/lib/capsulectl/plugins`. Its output lists
the checks that ran. It never runs through `sudo`, and it refuses a plugin
root on a path another user could change. When the only fault is group or
other write on your own directories under `$HOME` (a stock Ubuntu account, or a
host that makes the home `2770`), it removes that write access itself and reports it under
`plugin_root_healed`.
From a source checkout, `make install` installs the core and builds the plugin binaries (`capsulectl-<name>` in `$GOBIN`); each is then installed with `capsulectl plugin install`. `contractplugin/README.md` documents `contract`, `discover` and `map`.
See [docs/PLUGINS.md](docs/PLUGINS.md).

Release builds are reproducible: `scripts/release-build.sh VERSION COMMIT OUTDIR`
is the exact command the release workflow runs, so checking out a tag and running
it with the Go version in `go.mod` gives byte-identical binaries.

## Build from source

```bash
make build
./capsulectl --help
```

The artifact SDK and CLL dependencies are pinned to published commits.
`GOWORK=off go build ./cmd/capsulectl` needs no sibling checkout, local
replacement, or Python runtime. Do not commit machine-specific `go.work` files.

This CLI was previously installed as `capsule`, which collided on `PATH` with
the Python `capsule-emit` CLI (now `capsule-evidence`). If you installed the old binary, remove it so the
stale name does not shadow the new one:

```bash
BIN="$(go env GOBIN)"; GOPATH="$(go env GOPATH)"; rm -f "${BIN:-${GOPATH%%:*}/bin}/capsule"
make install   # installs capsulectl
```

## Commands

```text
capsulectl key generate --output SEED_FILE   # -o SEED_FILE
capsulectl key show-public SEED_FILE
capsulectl profile create --name NAME [configuration flags | --interactive]
capsulectl profile list
capsulectl profile show NAME
capsulectl profile update --profile NAME [configuration flags]
capsulectl profile retire NAME [--move-data NEW_DIR]   # rename to NAME-retired-YYYYMMDD; nothing recorded changes
capsulectl store init --profile NAME
capsulectl seal --profile NAME --request INPUT.json --output ARTIFACT.json
capsulectl emit --profile NAME --request INPUT.json --seal-output ARTIFACT.json
capsulectl get --profile NAME --capsule-id ID [--raw] [--output FILE.json]
capsulectl verify --profile NAME --capsule ARTIFACT.json|CAPSULE.json
capsulectl verify --bundle RECEIPT.html   # an HTML page that embeds a bundle
capsulectl verify --profile NAME   # no file flag: verify the profile's store
capsulectl verify --bundle BUNDLE.json [--witness-directory WITNESSES.json] [--trusted-cose-key HEX]... [--profile NAME]
capsulectl verify --history HISTORY.json [--holder-key HEX]...
capsulectl commitment find --directory URL|--a2a-card URL|--nostr-relay WSS_URL --node-id HEX|--file COMMITMENT.json [--node-key HEX]
capsulectl commitment publish --profile NAME --staple STAPLE.json --community acme-loop --binding acme/respond --out DIR [--yes --to ard|a2a|nostr ...]
capsulectl mailbox key new --output MAILBOX.key
capsulectl mailbox ask --commitment COMMITMENT.json --node-key HEX --request REQUEST.json
capsulectl mailbox poll --commitment COMMITMENT.json --node-key HEX --request REQUEST.json --request-event ID --output ANSWER.json
capsulectl mailbox inbox --mailbox-key MAILBOX.key --nostr-relay WSS_URL --out-dir DIR
capsulectl mailbox reply --mailbox-key MAILBOX.key --event DIR/ID.event.json --reply ANSWER.json
capsulectl http ask --request REQUEST.json --origin https://HOST|--request-url URL --output ANSWER.json
capsulectl http poll --request REQUEST.json --location URL --output ANSWER.json
capsulectl publish --profile NAME --request INPUT.json
capsulectl cll list --profile NAME --after SEQ [--through SEQ] [--limit 100] [--log-id LOG]
capsulectl cll append --profile NAME --capsule ARTIFACT.json
capsulectl cll verify --profile NAME --proof PROOF.json
capsulectl cll checkpoint create --profile NAME
capsulectl cll checkpoint publish --profile NAME --checkpoint MMR_SIZE
capsulectl cll checkpoint status --profile NAME --checkpoint MMR_SIZE
capsulectl doctor [--profile NAME] [--check-witness]
capsulectl doctor --install-check --profile NAME --expect-version TAG --expect-commit SHA --skills-dir DIR [--expect-skill-sha256 HEX] [--evidence-out FILE]
capsulectl book result open FILE [--format text|json]
capsulectl result build --profile NAME --result RESULT.json [--out CANONICAL.json] [--contract REF] [--capsule-out RECORD.json]
capsulectl book result build --profile NAME --result RESULT.json --out SEALED.json [--contract REF] [--capsule-out RECORD.json]
capsulectl book report build --bundle BUNDLE.json --card CARD --out report.html [--presentation P.json] [--permalink] [--base-url URL] [--dry-run]
capsulectl <plugin> [args passed to the plugin]   # a discovered capsulectl-<plugin> launcher
capsulectl plugin ls
capsulectl book migrate --profile NAME [--log-id NEW_LOG_ID]
capsulectl contract validate FILE --schema PATH_OR_URL [--json]
capsulectl contract diff A B [--schema PATH_OR_URL] [--json]
capsulectl discover --profile NAME --scope SCOPE.yaml --seal-output SCAN.json [--effects] [--format table|json]
capsulectl map CONTRACT --schema PATH_OR_URL --discover EFFECTS.json [--format text|json]
capsulectl bundle --profile NAME --root CAPSULE_ID --out BUNDLE.json [--html PAGE.html] [--closure-depth 2] [--producer-key HEX]
capsulectl disclose --profile NAME --root CAPSULE_ID --out BUNDLE.json [--html PAGE.html] [--payloads all|selected] [--suppress agent_input|agent_output] [--producer-key HEX]
capsulectl permalink --profile NAME --root CAPSULE_ID [--payloads all|selected] [--suppress ...] [--base-url URL]
capsulectl countersign request --profile NAME --service URL (--bundle BUNDLE.json | --root CAPSULE_ID [--producer-key HEX]) [--out FILE] [--window LABEL]
capsulectl countersign verify --profile NAME --directory URL_OR_FILE BUNDLE.json
capsulectl profile update --profile NAME --countersign-directory URL_OR_FILE   # the one directory a plugin's stored countersignatures resolve against
capsulectl book request --profile NAME --request FILE --responder NAME --output FILE
capsulectl book request --profile NAME --for RECORD_ID (--response FILE --responder-key HEX --responder-checkpoint-key HEX [--witness-directory FILE] | --absent-until TIME)   # --witness-directory: a deal profile
capsulectl book respond --profile NAME --request FILE --requester ID [--policy FILE] --output FILE
capsulectl book close --profile NAME --period day|week --counterparty ID [--date YYYY-MM-DD] [--since-last] [--peer FILE --peer-checkpoint-key HEX]
capsulectl book reconcile --profile NAME --period day|week --counterparty BOOK_ID --peer FILE --peer-checkpoint-key HEX
capsulectl judge pin FILE
capsulectl judge drift pin FILE_A FILE_B
capsulectl judge drift reports FILE_A FILE_B
capsulectl calibration summarize REPORTS_FILE RATINGS_FILE   # per judge pin: rated_count = scored_count + not_evaluable_count + out_of_scope_count + unrecognized_label_count; agreement is scored only on met/not_met pairs
capsulectl deal init|open|note|check|close|report|countersign|audit-host|tick --profile NAME [...]   # audit-host was `deal reconcile`, which still runs it with a warning for one release
capsulectl deal settlement --profile NAME --deal ID [--leg LEG.json ...] [--object OCTETS ...] [--payer-key HEX ...] [--payee-key HEX ...]   # a deal's own legs with the buyer's
capsulectl settlement status --leg LEG.json [--leg ...] [--object OCTETS ...] [--payer-key HEX ...] [--payee-key HEX ...] [--candidate-key-file COSE_KEY_FILE ...]   # settlement legs, checked offline; HEX is an Ed25519 public key or an ML-DSA key's COSE Key Thumbprint (SHA-256; for ML-DSA-87 also SHA-384); --candidate-key-file is a public COSE_Key an ML-DSA leg is verified under (it changes no key policy)
capsulectl book backfill run|status --profile NAME [...]
capsulectl deal canary run --profile NAME [--skill FILE] [--expect-version TAG] [--expect-skill-sha256 HEX]
capsulectl deal canary watch --log-id ID --expect-every DURATION [--witness URL] [--state FILE]
```

`contract`, `discover`, `map`, `judge`, `calibration`, `result` and `settlement`
are plugins, not base commands: each is built from `cmd/capsulectl-<name>`,
released here up to v0.1.21 (newer releases: see the notice at the top), and installed with `capsulectl plugin install
./capsulectl-<name>`; without it `capsulectl <name>` is an unknown command.
`capsulectl <command> --help` gives every flag; this list is the shape of each
command, not its full flag set.

`capsulectl --help` lists the commands under the five verbs the capsulectl skill and the plugin skill teach,
in the order Check, Record, Ask, Verify, Show, then every other command under
Expert; nothing is hidden, and a verb with no command is left out. A command
whose subcommands serve several verbs, such as `cll` (append records, list
shows, verify verifies), is under Expert and groups its own `--help` the same
way. Discovered plugins are under Expert at the top level.

`emit` is `seal`'s v4 name: the same seal/prepare/self-verify/write-to-file
operation, offered under both names (`seal` stays for existing callers).
`doctor` never opens a database connection or requires a profile; it reports
plugin trust, profile presence, signing-key-file permissions, and (only with
`--check-witness`) an unauthenticated reachability probe of the profile's
checkpoint endpoint. Under `plugins.doctors` it lists the command of each
trusted plugin whose metadata declares a `doctor` subcommand (for example
`capsulectl book doctor`), which checks what that plugin owns; the core runs
none of them. `book result open`, the book plugin's command, validates a Result v0
document against the Result v0 schema and prints its aggregate/coverage statement
as text (or `--format json`). A claim that is checked against the records it cites
is only checked against the schema there, since a file does not hold them;
`book result build` checks it against the book. `result build`, the result plugin's
command, seals a caller-supplied Result v0 into the profile's log
as one Capsule whose payload is the document and whose `references` cite,
`acted_on`, every record the claims cite. It checks the document with
agent-action-capsule's Result gate (`evidenceresult`: the schema and its
cross-element rules), refuses a citation the profile's log and artifact store
do not hold, and checks a close or calibration claim against every record in
the log, read by its Capsule ID with the payload original the artifact store holds for
it, or as withheld, as a bundle over the log carries it. Sealing the same
document again appends nothing. Then `cll checkpoint create`,
`disclose --root <capsule_id>` and `presentation build --bundle` (the
presentation plugin's) write the Result page. On a book profile it forwards to `book result build` until
v0.2.0. `book result build` runs the same document checks and writes the
same `--out` bytes, then seals the document into a jsonl profile's evidence
book as an `evidence_result` record whose statement is the document and
whose `cites` links name every book record the claims cite. It also refuses a
citation the book does not hold, or a close/reconcile claim whose state or
tallies differ from what the cited Close's links and statement read, and
then checkpoints so `disclose --root <record id>` can build a bundle on it.
Only UNILATERAL close claims can be sealed end to end today: a book holds
only its own records, and its own links to its Close never count, so AGREED
and CONTESTED wait on a way to bring the peer's record into the book.
`report build` verifies a held, disclosed bundle whose root is a sealed
Result (either carrier: the document itself, or the book record header
whose statement is the document), records `--card` and the optional
`presentation/v1` header in the embedded copy, and renders an offline
`report.html` through capsule-viewer's Go emitter with capsule-viewer's
page runtime (`go/pageruntime` in the capsule-viewer Go module go.mod
requires: its page code with agent-action-capsule's verifier, digest
pinned); `--permalink` mints the viewer fragment over the
same bytes and `--dry-run` writes the page marked draft.

validation, and it stands in for the `capsule-viewer` build. A plugin is an
executable named `capsulectl-<name>` on a trusted plugin root: discovery wires
it up as `capsulectl <name>`, `plugin ls` lists what was found and what was
refused and why, and no core verb is ever replaced by one. The plugin
contract (`cli-plugin/v1`: discovery roots, handshake, and what a plugin can
never change) is all in [docs/PLUGINS.md](docs/PLUGINS.md).

`--html PAGE.html` on `bundle` and `disclose` also writes the bundle as one
self-contained page: the bundle embedded and capsule-viewer's page
runtime (`go/pageruntime`, with agent-action-capsule's verifier), which checks it
with no network when the page is opened. The file must be new. A permalink
carries its bundle in the link and takes no `--html`.

**Pages need the `presentation` plugin.** The core carries no page runtime: it
hands every `--html` line, and `presentation build` and `presentation list`,
to `capsulectl-presentation` (built from this repository's
`cmd/capsulectl-presentation`, released here up to v0.1.21 as
`capsulectl-presentation-<version>-<os>-<arch>`; newer releases: see the notice at the top). Install it once beside the
capsulectl release it was built for (`capsulectl plugin install` refuses a plugin
built for another release). The plugin has its own version number; its release
notes name the capsulectl release it was built for. From that plugin release, save the
`capsulectl-presentation-<version>-<os>-<arch>` file as `capsulectl-presentation`,
then `capsulectl plugin install ./capsulectl-presentation`.
Without it, `--html` refuses before it reads anything, writes a file or records
a disclosure, and says so with that command; nothing is lost, and the same line
works once the plugin is installed. (A profile whose log a plugin keeps never gets a
page from anyone: that plugin answers the line, as before.) The commands, flags and pages are the ones
capsulectl v0.1.5 wrote itself.

A page is written only for a bundle `verify --bundle` calls VALID, and only when a
disclosed `report/v1` root shows every row. Otherwise no page is written: `bundle`
still writes the bundle (`verify --bundle` states its verdict), and `disclose` writes
nothing and puts no disclosure on record. A jsonl profile writes no page: its bundle
carries its evidence book's records about what you sealed, not the records themselves.

Every bundle `bundle`, `disclose`, `permalink`, `countersign request --root` and
`close --bundle-out` build declares the producer's own Ed25519 key in the `producer-key/v1` bundle
extension, `{"extensions": {"producer-key/v1": {"public_key": "<64 lowercase hex>"}}}`:
by default the public half of the profile's signing key (the key that sealed
its records), or `--producer-key HEX` when the operator countersigns with a
different key of its own (`close --bundle-out` takes no `--producer-key` and
always declares the profile's signing key). The extension is covered by the bundle digest, so it
is fixed before anyone countersigns. A viewer, and `countersign verify`, reports
a countersignature by the declared key as not independent. A profile with no
signing key declares none.

`countersign verify` reports a countersignature as `not_independent`, with
`"independent": false`, when its signer key is a trusted producer key, the
declared producer key, or a key that signed a record in the Bundle (Ed25519: a
countersigner's key is Ed25519, so a record signed with another algorithm never
matches, and a record whose signature does not verify names no key).

Any other signer's key is not tied to a record key this CLI could read, which is
not a finding of independence. Its `detail` reads "signed by a key not tied to
any record key in this Bundle", and its report has no `independent` member. Read
`state`: on a `resolved` or `unresolved_signer` report the member is absent
because the key is not tied to a record key, never because it is independent; an
`invalid` or `unverified` entry omits it too, as no matching ran.

A countersignature by a different key of the same party is not caught by key
matching.

`countersign verify` resolves each signer against the countersigner directory
named by `--directory`, which is required. It takes an HTTPS URL or a local
file, holding either a bare array of rows (`[{"name": ..., "key_ids": [...]}]`)
or an object with a `countersigners` array. The CLI privileges no list: you
choose the one you trust. A signer the directory does not list is reported as an
unresolved signer, and the command exits partial (3).

`deal` seals a deal's baseline and, when the host calls it, checks each point
of no return (pay, commit, sign, share) against it. The check is advisory: it
holds an action only where the host runs it from a pre-action hook. A deal
profile checkpoints on a fixed schedule, its checkpoint cadence, but a card from a
default profile reads signed, not witnessed: the default profile names no Transparency
Service, so no witness Receipt covers the card's anchor. A holder who sets
`checkpoint.endpoint` to a `scrapi+https://` Transparency Service gets witnessed cards. A
cadence tick is one checkpoint of hashes, at the profile's `cadence.interval` (the
plugin that keeps the log sets its default; its skill documents the witness cadence), whether or not anything happened, never on activity.
`cll checkpoint cadence --wait-up-to D`, scheduled every D (D is a duration
you choose, not a protocol value), is its poll: a run with no tick due
publishes nothing.

`deal audit-host` reads the host's execution records afterwards and lists
consequential actions that have no deal record; see the deal skill, in the
deal plugin's repository.

**Keeping the poll running.** capsulectl has no scheduler or daemon of its own: nothing
runs the poll unless the machine does, and without it no cadence checkpoint is published,
so nothing new is witnessed (a profile with no `checkpoint.endpoint` stays signed, not
witnessed, either way). Run the same command every D (use the same D for `--wait-up-to`)
from whatever the machine has, naming capsulectl by its full path and `--profile` as
the install wrote it:

- cron: `*/5 * * * * "$HOME/.local/bin/capsulectl" --profile deal cll checkpoint cadence --wait-up-to 5m >> "$HOME/checkpoint-cadence.log" 2>&1`
- launchd (macOS): a LaunchAgent whose `ProgramArguments` are that command without the
  redirect (launchd runs no shell, so give the absolute path), whose `StartInterval` is
  300, and whose `StandardOutPath` and `StandardErrorPath` name the log file.
- systemd (Linux): a user `.service` that runs that command without the redirect
  (`ExecStart=` runs no shell; `%h` is the home directory, and the output goes to
  `journalctl --user -u NAME`), and a `.timer` with
  `OnActiveSec=0`, `OnUnitActiveSec=5min` and `[Install] WantedBy=timers.target`,
  enabled with `systemctl --user enable --now NAME.timer`
  (`loginctl enable-linger` keeps it running when you log out).
- a container or box with none of these (a plain Ubuntu container): make the loop the
  container's entrypoint, or run it under any supervisor you already have. The `sleep`
  runs beside the poll so a run starts every 300 seconds, not 300 seconds after the last
  one ends:

  ```
  while true; do
    sleep 300 &
    "$HOME/.local/bin/capsulectl" --profile deal cll checkpoint cadence --wait-up-to 5m >> "$HOME/checkpoint-cadence.log" 2>&1
    wait
  done
  ```

  A loop run in a terminal stops when that terminal closes, and so do the checkpoints.

The book verbs (`capsulectl book close`, `reconcile`, `request`, `respond`)
and a book profile's log (`publish`, `cll append`, `cll list`) run over an
evidence book from the book library, in the book plugin. The CLI does not
implement an evidence book of its own: it chooses windows, reads files and
writes results, and the library composes every proof. A profile declares
whether its log is the core's CLL (`log: cll`) or an evidence book
(`log: book`).

`cll list --log-id LOG` reads another log in the profile's store: a deal
profile keeps each deal in its own log, `deal/<deal id>`, and a deal profile
written by an earlier release has no `log_id` at all, so it needs `--log-id`.

Every input error (exit 2) names the flag, field or file at fault and what is
expected. It never prints a secret: a mistyped flag value is not echoed, only
the flag's name.

`backfill` imports an agent host's own records (tool calls, sub-tasks, spend
approvals) after the fact, as a watermark poll by monotonic cursor: every new
row by digest, and the rows near a consequential signal as Capsules in
provenance mode `backfilled`. It shows effects only, never an amount charged
or an approval, and it gives detectability of absence, not prevention. It is
the book plugin's; its `BACKFILL.md` moved with it.

`deal canary run` plays a scripted DEMO deal on a profile of its own and ticks that
profile's cadence log only when every step succeeded; `deal canary watch` reads the
log's last checkpoint from the public witness and exits 6 with one line when it
has stopped advancing or its history was rewritten. Absence is the alarm, seen
from outside with no access to the host; both are the deal plugin's, with their
guide and workflow templates in its repository (`docs/CANARY.md`,
`examples/`).
A harness for test accounts on an agent host (`doctor --install-check`, a
scheduled outside verdict, what each check catches and its limits) is in
[docs/HARNESS.md](docs/HARNESS.md).

`profile show` takes the profile name as its positional argument. Commands
outside profile management that access a configured target require `--profile`.
Connection settings and credentials are accepted only by profile create/update.
Each invocation gets a fresh Cobra/Viper instance. No automatic environment
override is enabled.

## What is in this repository

| Path | What it is |
|---|---|
| `cmd/capsulectl/` | the CLI's entry point |
| `cmd/capsulectl-presentation/` | the presentation plugin's entry point: the page renderer (`bundle --html`, `disclose --html`, `presentation build|list`) |
| `presentationplugin/` | the page renderer's code, the one package that imports capsule-viewer; its built-in presentation manifests and fixtures live here |
| `cmd/skillgen/` | the second binary: renders the agent skill from its spec ([Agent skill](#agent-skill-claude-code-and-codex)) |
| `cmd/capsulectl-<name>/` | the entry point of the `contract`, `discover`, `map`, `judge`, `calibration`, `result` and `settlement` plugins |
| `contractplugin/`, `judge/`, `resultplugin/`, `settlementplugin/` | the code of those plugins (`contract`, `discover` and `map` share `contractplugin/`; `judge` and `calibration` share `judge/`) |
| `dealcheck/` | the deal-check code (materiality predicates, action records, the deal rules checker) that the deal plugin imports; temporary, out of the core |
| `settlement/` | the settlement leg records, read and checked; public for the deal plugin until settlement verification moves to agent-action-capsule |
| `neutralnames/` | the repository walk test: no company plugin or community name, no private attribution in comments |
| `contractplugin/schemas/` | the embedded evidence-contract schema (a byte copy of capsule-engine's, pinned by digest) |
| `schemas/skill-spec-v0.json` | the schema a skill spec is validated against |
| `skills/` | the `capsulectl` skill and the `capsulectl-discover` plugin skill (both generated), with a contributor demo script; `skills/SKILL-SPEC.md` is the spec format |
| `action.yml` | the `Seal PR Capsule` GitHub Action ([below](#github-action-seal-a-capsule-per-pull-request)); its profile is [docs/PR-CAPSULE-PROFILE.md](docs/PR-CAPSULE-PROFILE.md), and `scripts/pr-capsule-*.sh` are its steps |
| `docs/` | plugins, release transparency, the test-account harness, the PR capsule profile, and design notes |
| `examples/` | a workflow file to copy: adopting the PR-capsule action |
| `scripts/` | `test.sh` (`make test`), `release-build.sh` (the reproducible release build), the PR-capsule steps, `check-html-render.sh`, which opens the report example's page in headless Chrome (with `lib/page-checks.sh`), and the CI checks `check-neutral-deps.sh` and `check-moved-paths.sh` |

## Profile setup

These identifiers select different layers:

| Setting | Meaning |
| --- | --- |
| `--name` | Local profile name. Commands that operate on a configured target select it with `--profile`; `profile show` takes it positionally. |
| `--type` | Storage backend: `jsonl`, `sqlite` or `mysql` (or `ledger`, [read-only](#read-a-ledger)). The three are peers: each holds both the artifact store and the log (for `jsonl`, the log is the profile's evidence book). |
| `--jsonl-path` / `--sqlite-path` / `--mysql-database` | Where the storage lives for the selected type: a JSONL directory, a SQLite database file, or a MySQL database. |
| `--namespace` | Artifact SDK logical grouping within `capsule_store_capsules` and `capsule_store_artifacts`. Records are addressed by namespace and Capsule ID. Not a database/schema or an authorization boundary. |
| `--log-id` | CLL log within shared `cll_*` tables, not a table name. |
| `--trusted-key` | Independently provisioned Ed25519 producer public key used to verify Capsule signatures. Not a password or a private signing key. Never trust a key merely because the artifact supplies it. |
| `--trusted-cose-key` | An ML-DSA producer public key as a hex COSE_Key (repeatable), in `trusted_cose_keys`: a key list this verifier configures. The artifact store trusts these keys beside the `--trusted-key` ones, so a record already signed with a listed key is accepted by `cll append`, `get`, `verify --profile` and bundle building. `capsulectl publish` itself still signs with the profile's Ed25519 key; a Go caller signs with ML-DSA through `Target.PublishWith`. No HTML page is written and no `permalink` is made for such a bundle yet: the page cannot check ML-DSA signatures. Also used by `verify --capsule` and `verify --bundle` (which also takes the flag itself), by `get` and `verify` on a `ledger` profile, and by `countersign request` on a time-marked record. Ed25519 keys stay in `--trusted-key`. |

One store (a JSONL directory, a SQLite file or a MySQL database) can contain both
`example-investigation` and `evaluations` namespaces in the same artifact tables. Storage
permissions (database grants, file modes), not namespace names, control access.

For profile `example-investigation`, the default file is
`~/.config/capsule/profiles/example-investigation.yaml`, or
`$XDG_CONFIG_HOME/capsule/profiles/example-investigation.yaml` when `XDG_CONFIG_HOME` is set.
Use `capsulectl profile show example-investigation` to inspect it with secrets redacted.
Use `capsulectl profile list` to list configured profile names without reading
or displaying their contents. Listing discovers filenames only; `profile show`
validates the selected file and its owner-only permissions.

Profiles live in `$XDG_CONFIG_HOME/capsule/profiles/NAME.yaml`, falling back to
`$HOME/.config/capsule/profiles/NAME.yaml`. Files must be owner-only regular files
(mode 0600). Creates never overwrite existing files; updates replace atomically.
Profile show redacts literal secrets. Use protected file or explicitly named
environment references instead of literal secret flags, which may leak through
shell history and process listings.

A SQLite or JSONL profile needs no server (see the
[quickstart](#quickstart-no-database-server)). A MySQL profile:

```bash
capsulectl profile create --name evaluations \
  --type mysql --namespace evaluations --log-id evaluation-results \
  --mysql-host db.example --mysql-database capsules --mysql-user publisher \
  --mysql-password-file /protected/mysql-password \
  --signing-key-file /protected/producer-seed.hex \
  --trusted-key <independently-provisioned-producer-public-key-hex>
capsulectl store init --profile evaluations
```

Signing files contain a 32-byte Ed25519 **seed** encoded as 64 hex characters.
Public trust pins are independently provisioned 32-byte Ed25519 keys in hex,
not keys learned from the Capsule being verified. A publishing profile must
explicitly include its own producer signing key in `trusted_keys`; publish
rejects a missing pin before connecting. Offline seal does not require a pin.
Checkpoint signing and trust
are separate from producer signing and trust.

Equivalent MySQL profile before store initialization (a SQLite or JSONL profile
has `type: sqlite` or `type: jsonl` and only `connection.database`, set to the file
or directory path):

```yaml
name: evaluations
type: mysql
namespace: evaluations
log_id: evaluation-results
connection:
  host: db.example
  port: 3306
  database: capsules
  tls: 'true'
credentials:
  username: publisher
  password:
    file: /protected/mysql-password
signing:
  file: /protected/producer-seed.hex
trusted_keys:
  - <producer-public-key-hex>
checkpoint:
  signing:
    file: /protected/checkpoint-seed.hex
  trusted_keys:
    - <checkpoint-public-key-hex>
  endpoint: https://checkpoint.example
  public_key: <independently-provisioned-witness-public-key-hex>
  token:
    env: CHECKPOINT_TOKEN
```

Each secret supports exactly one of `value`, `file`, or `env`. Flag parity:
`--mysql-password[-file|-env]`, `--signing-key[-file|-env]`,
`--checkpoint-signing-key[-file|-env]`, `--checkpoint-token[-file|-env]`, `--token[-file|-env]`.
Other configuration flags include `--trusted-key`, `--trusted-cose-key`, `--checkpoint-trusted-key`,
`--checkpoint-endpoint`, `--checkpoint-public-key`, `--mysql-tls`, `--read-only`, `--url`.
To change secret source on update, explicitly clear the previous source flag;
conflicting sources are rejected instead of silently taking precedence.

JSONL, SQLite, and MySQL are peer backends (the same three
[CLL Go](https://github.com/action-state-group/checkpointed-local-log/tree/main/go) provides); each profile
selects one with `--type`:

- JSONL is an inspectable, single-writer append-only journal. `--jsonl-path`
  sets `connection.database` to a directory holding `artifacts.jsonl` and
  `book/`, the profile's evidence book, which is its one log: `publish`,
  `cll append`, `cll list`, `cll checkpoint`, the bundle verbs and the book
  verbs (`close`, `reconcile`, `request`, `respond`) all use it, and it needs
  `--operator`: `profile create` and `profile update` refuse a jsonl profile
  with a log_id and an empty one. No host, port, or TLS. `cll list` keeps the same fields
  (`capsule_id` is the published capsule) and lists only entries that record a
  capsule; `--all` also lists the book's internal records. `cll list` and
  `cll checkpoint status` read the book's files without opening it, so a
  read-only profile needs no signing secret. A JSONL store made by an earlier
  capsulectl keeps its log in `cll.jsonl`; `book migrate` moves those entries
  into the book once, in order, always under a new `--log-id`, and every other
  command refuses the profile until it has.
- SQLite uses WAL transactions and supports multiple handles in one process.
  Artifact and CLL data share one file, set with `--sqlite-path`.
- MySQL uses transactional row locking and supports multiple processes.
  Artifact and CLL data share one database.

A `mesh-plugin` profile holds no storage. It points `--url` at a mesh node's
management API (for example `http://127.0.0.1:3131`), and the read-only `book`
verbs ask another party's book through that node's evidence-request/1 tool:

```
capsulectl profile create --name my-node --type mesh-plugin --url http://127.0.0.1:3131 --requester-id <node-peer-id>
capsulectl book head    --profile my-node --party <peer-id> [--responder-checkpoint-key <hex>]
capsulectl book get     --profile my-node --party <peer-id> --capsule-id <id>
capsulectl book list    --profile my-node --party <peer-id> --selector <id1..id2> [--page-size N] [--page-token T]
capsulectl book request --profile my-node --party <peer-id> --request request.json
```

`--requester-id` is the node's own full peer id (64 lowercase hex; not the
short id its status shows). Each request names it as `requester_id` unless the
request already names one. The node would otherwise add its own id before
forwarding, and the party would digest a request other than the one sent, so
its refusal would not bind. capsulectl never derives the id: a profile without
one sends nothing until the request names a requester.

Each verb sends the request in canonical form: sorted keys, compact,
printable ASCII, 64-bit integers only. That is the form the party digests
after the node re-encodes it; a request that cannot be sent that way is
rejected before anything is sent. Each verb prints the party's answer
(`response`, re-encoded compactly, so check its signed fields rather than
hashing it) and the SHA-256 of the request it sent (`request_digest`), and
classifies the answer:

- An `artifact` must answer the subject kind that was asked. Its bundles are
  carried, not verified: verify them with the party's keys before relying on
  them. `book get` also checks the bundle's stated `capsule_id`.
- A `refusal` is accepted only if its Ed25519 signature verifies offline and it
  names that exact request. That proves the holder of its `signer` key refused
  this request. It does not prove who that key belongs to: pass `--responder-key`
  (the party's signing key, obtained independently) and a refusal under any other
  key is rejected, and `signer_pinned` is true.

`book head` verifies the signed statement of the newest checkpoint the party
reports and checks every reported field against it. It cannot tell whether the
party is withholding a newer one. With `--responder-checkpoint-key`, it rejects
a head signed by any other key.

An optional node token (`--token[-file|-env]`) is sent as a bearer token only
over https or to a loopback address, and redirects are never followed.
Profiles of this type cannot `store`, `publish` or list a log; those verbs
reject them.
Several profiles may share a physical database or reference the same log. The CLI
does not bind a log to a single artifact namespace; callers must consistently
select the intended namespace when writing and reading a log's artifacts.
Log IDs are restricted to lowercase ASCII letters/digits and `._:/-`, starting
with a letter/digit (maximum 191 bytes): this avoids collation aliases in the
current CLL MySQL schema. Namespace and profile names use letters/digits, `_`,
and `-`, maximum 64 characters. For MySQL, TLS defaults to verified TLS (`true`);
explicit `false` is intended only for isolated local development. No insecure TLS
fallback. SQLite and JSONL profiles are local files and take no TLS setting.

`store init` provisions only the configured artifact SDK and CLL schemas.
Initialization is idempotent. The CLI owns no database tables. Profiles select
the database, artifact namespace, and log ID directly. Existing SDK storage
can be used without CLI initialization. Retries must use the intended target
and signing configuration.

## Seal request and stored artifact

`seal` is offline and creates a new mode-0600 artifact file. The JSON request
uses emit.Input's exported field names for Capsule metadata; fields are validated
by the emitter. The outer request schema is application neutral:

```json
{
  "spec_version": "capsule-seal-request/v1",
  "capsule": {
    "ActionID": "evaluation-42",
    "ActionType": "fyi",
    "Operator": "example-operator",
    "Developer": "example-developer",
    "Timestamp": "2026-09-08T12:00:00Z"
  },
  "payload": {"case": 42, "judgment": "supported"},
  "agent_output": {"next_action": "inspect configuration"}
}
```

Payload and agent output are optional, independent JSON values. Omission differs
from explicit JSON null. Their original JSON bytes are retained with explicit
SDK digest bindings. Optional `model`, `runtime`, and `artifacts` fields support
emitter model metadata and additional SDK artifact records, including effect
preimages. Duplicate artifact names, inconsistent commitments and invalid
signatures fail closed. Composition and selective disclosure are not CLI v1
request forms.

An artifact file is the SDK's `artifact.Record` JSON: `capsule_id`, `capsule`,
`producer_envelope`, and `artifacts`. Byte fields use JSON base64, preserving exact
sealed bytes and exact originals. It is **not** raw Capsule JSON alone. CLL entries
contain only the decoded 32-byte Capsule ID and ordered position/time.

`verify --capsule` also reads a bare Agent Action Capsule, as capsule-evidence seals
it: the capsule's own fields with an inline `signature` (the hex COSE_Sign1
producer envelope over `capsule_id`) and `key_id`. The file's shape is read from
its members, never guessed, and named in the output (`shape`: `artifact-record`
or `capsule`); a file with the members of both, or of neither, is refused. A
bare capsule gets the same checks: its `capsule_id` recomputed, its signature
under its `key_id`, and that key held to the profile's trusted keys. It carries
no retained originals, so its committed digests are not rehashed, and the
output says so. A `signature` or `key_id` that is present but not a string fails
(exit 1); only a capsule without the members reads as carrying no signature.

An ML-DSA (COSE alg -49 or -50) signature names its key only by a thumbprint (`kid`), so
it is checked under the COSE_Keys the profile lists in `trusted_cose_keys`
(`profile update --profile NAME --trusted-cose-key <hex COSE_Key>`); a key carried by the file
is never used. Under a listed key, a good signature reads
`producer_signature_and_trust: passed` and a bad one fails (exit 1). With no
listed key matching the `kid`, the signature is not checked:
`producer_signature: not_performed`, naming the `kid`, with `producer_trust:
not_performed` and exit 3. This is not a failed signature. If the record's
`key_id` cannot be the key the `kid` names, the record fails (exit 1) instead.
The flag sets the whole list, so repeat it for each key to keep.

`countersign request` checks a record's time marker under the same listed keys:
a time-marked ML-DSA record whose key is not listed refuses the bundle as not
checked, and nothing is sent.

`verify --profile NAME`, with none of `--capsule`, `--bundle` and `--history`,
verifies what the profile's store holds. It reads the whole CLL in sequence
order and, for each entry, the artifact record it names. The store authenticates
each record as it reads it: the record's `capsule_id` is the entry's, its
producer signature verifies under the profile's trusted keys, and its retained
originals match the capsule's digests. It then runs agent-action-capsule's
store checks once over every capsule in the log, such as each chain parent
being present; an entry whose record could not be read still counts as present,
so its children do not read as orphans.

The output gives `log_id`, `entries`, `records_passed`, `store_checks` and two
lists whose items each name the entry's `sequence` and `capsule_id`, the `check`
(`record`, `originals` or `store_checks`) and the `reason`:

- `failed` (exit 1): a missing record, an edited record, an untrusted signer, a
  failed store check;
- `could_not_check` (exit 3): an original that is not retained or not verified,
  or store checks the verifier could not run.

`store_checks` is `passed`, `failed`, or `incomplete` when some capsules could
not be checked (a record that could not be read, or the verifier could not run).
Exit 0 means every check passed. `checkpoint` and `business_truth` are always
`not_performed`: this does not verify checkpoints (use `cll verify`) or whether
what a capsule says is true. It refuses a profile whose log a plugin keeps.
With `verify --capsule` and `verify --bundle`, this covers single capsules,
bundles and stores, so no agent-action-capsule CLI is needed on this path.

`get` uses the SDK directly, including signature trust, inventory integrity and
bound-original verification. Reading artifacts requires only read access to the store (SELECT on the artifact SDK tables for MySQL; read permission on the file or directory for SQLite and JSONL).
It does not open CLL or require private signing keys.
`--output` writes readable JSON by default, or the exact-byte SDK record with `--raw`; stdout adds `spec_version` alongside the selected representation's fields. Artifact ordering is not meaningful: use names.
Unbound attachments are explicitly not producer-authenticated original content.

### Readable output and exact-byte export

`get` decodes byte fields by default: JSON becomes a JSON value, UTF-8 text
becomes a string, and other binary data becomes an object with `encoding` set
to `base64` and `data` containing the encoded bytes. This applies to both
stdout and `--output`. Artifact binding and retention metadata remain visible.

Use `get --raw --output ARTIFACT.json` for the original SDK record accepted
by `verify` and `cll append`. Readable output is a display representation, not
a round-trip format for signed bytes. `seal --output` remains an exact-byte
SDK export. No stored bytes, digests, or Capsule IDs change.

```bash
capsulectl get --profile example-investigation --capsule-id <capsule-id> | jq '.capsule'
capsulectl get --profile example-investigation --capsule-id <capsule-id> |
  jq '.artifacts[] | select(.name == "payload") | .content'
```

## Example: read a deployment's investigation records

Replace the placeholders with the deployment's database connection, configured
`aac.log-id`, and independently obtained producer public key. The artifact
namespace must match the writer's namespace. This does not trigger an investigation.

```bash
chmod 600 /protected/example-investigation-db-password

./capsulectl profile create \
  --name example-investigation \
  --type mysql \
  --namespace example-investigation \
  --log-id <investigation-log-id> \
  --mysql-host <investigation-db-host> \
  --mysql-database example_investigation \
  --mysql-user <read-only-db-user> \
  --mysql-password-file /protected/example-investigation-db-password \
  --trusted-key <producer-public-key-hex> \
  --read-only

./capsulectl profile show example-investigation

./capsulectl get \
  --profile example-investigation \
  --capsule-id <capsule-id> \
  --raw --output investigation-artifact.json

./capsulectl verify \
  --profile example-investigation \
  --capsule investigation-artifact.json

jq -r '.artifacts[] | select(.name == "payload") | .content' \
  investigation-artifact.json | base64 --decode | jq .
```

The password file contains the database password. The trusted key is the 64-hex
Ed25519 public key, not the private seed. A reader needs neither a signing key nor
`store init`: do not initialize storage just to read existing artifacts. The
exported file is an SDK artifact record, not plain investigation JSON; the last
command decodes its retained payload. Decoding alone is not verification.

For a tunnel, use its local host and `--mysql-port`. Verified TLS must still
match the database certificate; do not disable verification merely for a tunnel.

This read-only profile can run `cll list` against an existing log and read
checkpoint status from CLL witness rows without initialization. It cannot
append, publish, create checkpoints, or initialize storage.

## Example: a self-checking report of records you sealed

Turn records you sealed into one portable report: a bundle (`bundle.json`) and a
self-contained page (`report.html`) that checks itself when opened, with no network.
The report is itself a sealed record, a `report/v1` root whose rows cite the records,
so the page shows each row with the record behind it.

Use a **SQLite** profile with a log. Its bundles carry the sealed records themselves.
A JSONL profile's bundles carry its evidence book's records about them instead, so a
report root's rows cannot be shown from one.

Run this in an empty directory (it needs `jq` and the `presentation` plugin, installed once with `capsulectl plugin install ./capsulectl-presentation`). It is the script CI runs:

```bash
# The page is the presentation plugin's: stop before writing anything without it.
capsulectl plugin ls | jq -e '.plugins[] | select(.name == "presentation")' >/dev/null ||
  { echo "install the presentation plugin first: capsulectl plugin install ./capsulectl-presentation" >&2; exit 1; }
public=$(capsulectl key generate --output ./seed | jq -r .public_key)
capsulectl profile create --name example --type sqlite --sqlite-path ./store.db \
  --operator "Example Operator" --signing-key-file ./seed --trusted-key "$public" \
  --log-id example-log --checkpoint-signing-key-file ./seed --checkpoint-trusted-key "$public"
capsulectl store init --profile example

# Two records, each a capsule-seal-request/v1 file; publish prints its capsule_id.
cat > check-config.json <<'EOF'
{"spec_version": "capsule-seal-request/v1",
 "capsule": {"ActionID": "check-config", "ActionType": "fyi", "Operator": "example-operator",
             "Developer": "example-developer", "Timestamp": "2026-10-07T00:00:00Z"},
 "payload": {"check": "config file", "result": "same"}}
EOF
cat > check-permissions.json <<'EOF'
{"spec_version": "capsule-seal-request/v1",
 "capsule": {"ActionID": "check-permissions", "ActionType": "fyi", "Operator": "example-operator",
             "Developer": "example-developer", "Timestamp": "2026-10-07T00:00:00Z"},
 "payload": {"check": "permissions", "result": "different"}}
EOF
config=$(capsulectl publish --profile example --request check-config.json | jq -r .capsule_id)
permissions=$(capsulectl publish --profile example --request check-permissions.json | jq -r .capsule_id)

# The report root cites each record twice: in capsule.References, so the bundle
# carries the record, and in its row, so the page shows it.
jq -n --arg config "$config" --arg permissions "$permissions" '
  def cite($id): {type: "agent-action-capsule", digest_alg: "sha256", digest: $id, citation_purpose: "acted_on"};
  {spec_version: "capsule-seal-request/v1",
   capsule: {ActionID: "report", ActionType: "fyi", Operator: "example-operator",
             Developer: "example-developer", Timestamp: "2026-10-07T00:01:00Z",
             References: [$config, $permissions] | map({Type: "agent-action-capsule", DigestAlg: "sha256",
                                                        Digest: ., CitationPurpose: "acted_on"})},
   payload: {spec_version: "report/v1", title: "Example checks", rows: [
     {row_id: "config", label: "Config file", status: "same", reason: "unchanged since the last run",
      references: [cite($config)]},
     {row_id: "permissions", label: "Permissions", status: "different", references: [cite($permissions)]}]}}' \
  > report-request.json
report=$(capsulectl publish --profile example --request report-request.json | jq -r .capsule_id)

capsulectl cll checkpoint create --profile example
capsulectl disclose --profile example --root "$report" --out bundle.json --html report.html
capsulectl verify --bundle bundle.json
```

**What `verify --bundle` checks.** It says `VALID` (exit 0) when all of these check out:

- the checkpoint's signature;
- the interval coverage;
- each record's place in the log;
- the citation closure;
- the records' signatures;
- every disclosed payload against what its record sealed.

A record or payload changed after sealing makes it `INVALID` (exit 1). `INCOMPLETE`
(exit 3) names what the bundle does not show.

**What VALID rests on.** It means the signatures verify under the keys the bundle
itself carries: each record's `key_id`, and the key in the checkpoint's signed
statement. It does not mean they are keys you already trust. To trust the signer,
compare those keys with the producer's public key, obtained some other way.
An ML-DSA-65 or ML-DSA-87 record is different: its `key_id` is only a thumbprint,
so its signature is checked only under a key you give
([ML-DSA records in a bundle](#mldsa-records-in-a-bundle)).
For an Ed25519 signer (an ML-DSA
`key_id` in that list is a thumbprint, not a key):

```bash
jq -r '.records[].key_id, .checkpoint.key_id' bundle.json | sort -u   # here: "$public"
```

This example has no witness receipt. That does not lower the verdict, and nobody
but the producer has vouched for the checkpoint.

**What the page checks.** In the browser, the page checks the records, the disclosed
payloads, the citation closure and the log proofs. It does **not** check:

- the checkpoint's signature;
- the records' signatures.

It says "Contents checked" for a bundle that `verify --bundle` calls
`INCOMPLETE` too. Run `verify --bundle` for the verdict.

**Order matters.** Publish everything and cut the checkpoint before you disclose:
a bundle proves the records its checkpoint covers. Each `disclose` puts the
disclosure on the log as a sealed capsule (`action_id` `capsulectl-disclosure`,
its input the disclosure record: ids, digests, labels and a random nonce, never
a disclosed byte). A later report carries that capsule, proven in the log, with its input
withheld, so one party's copy never shows what was disclosed to another.

## Publication and recovery

`cll append` accepts an existing artifact file, persists it through the SDK,
then appends its Capsule ID. Missing required originals prevent a new append.

`publish` seals the supplied request, persists the complete record through the
artifact SDK, then calls CLL's identity-idempotent append using the Capsule ID.

For retries, retain the complete request (including ActionID and Timestamp),
signing configuration and target. Repeat the same command. A lost append response
is safe to retry: CLL returns the existing sequence for that Capsule ID. Changed
requests are new publications, not conflicts against an earlier business key.
There is no background recovery guarantee or atomic transaction across storage
and CLL. A failed delivery leaves the persisted artifact available for retry.
Purged originals are never recreated; publish fails rather than bypassing the
artifact SDK's retention checks. Use CLL lookup to inspect prior delivery.

## Checkpoints and verification

Checkpoint creation uses cll-go's runner, signed COSE representation, MMR state
and durable witness rows. The returned `checkpoint` identifier is **MMR size**,
not sequence count. Each checkpoint commits only the selected log's prefix.
CLL persists exact checkpoints and a witness identity derived from the HTTPS
endpoint and pinned witness key. Status and publish select that existing witness
row and verify its checkpoint signature, trusted signer, log and MMR size.
Endpoint/key changes cannot redirect an old delivery: the new target has no row
for that checkpoint, so the command returns not-found (exit 1). Credential
rotation does not change the target. No HTTP success is treated as witnessing:
cll-go verifies the receipt and persists retry/backoff state. Errors persisted by
the submitter suppress service bodies, URLs and credentials.

The latest CLL checkpoint and the statement returned by `checkpoint create`
are available without a configured witness.

`cll verify` takes JSON with `checkpoint` (base64 signed bytes) and, to check
inclusion, `capsule_id` with `inclusion_proof`, the structured MMR proof (`V`,
`Kind`, `Size`, zero-based `LeafIndex`, and `Witness`, `PeaksLeft` and `PeaksRight`
as arrays of base64 nodes). A checkpoint of a log under a plugin profile's
`log_id`, such as a book's monthly window, is checked by that plugin, which must
be installed. It verifies
the profile's expected log, trusted signer, embedded consistency proof and optional
inclusion through cll-go. It does not prove producer signatures or business truth.
No trusted external prefix/time is inferred merely from a self-consistent checkpoint.

`verify --bundle BUNDLE.json` checks an Evidence Bundle (`evidence-bundle/v2`,
draft-mih-zhang-agent-disclosure-bundle-03) offline. It needs no network, and
no profile or key unless a record is signed with ML-DSA
([ML-DSA records in a bundle](#mldsa-records-in-a-bundle)). It checks:

- every record's identity;
- every record's producer signature (`signature`: the hex producer envelope;
  `key_id`: the signer's key);
- citation closure to the declared depth;
- the checkpoint: `checkpoint.cose` must verify, and every signed field the
  file states (`log_id`, `mmr_size`, `root`, `key_id`, `timestamp`,
  `prev_size`, `prev_root`) must equal its signed value;
- interval coverage and each record's inclusion under that checkpoint;
- disclosures.

The verdict also applies parts of AAC's strict reading, which goes beyond Disclosure Bundle -01: the record and producer-signature checks; for a `producer-selected` bundle (a selection -01 does not define; -03 §6.2 does), the strict interval coverage and per-record membership; and the strict `category_coverage` check. A bundle whose `category_coverage` member fails `category_coverage_form` or `category_coverage_signature` prints `INVALID`, as AAC's strict verifier does, and the report lists the member's five properties. `verify --bundle` supplies no category sets, Evidence Request or record categories, so `category_coverage_set_registered`, `category_coverage_request` and `category_coverage_consistency` are not decided here (they print `NOT_PRESENT`, `INCONCLUSIVE` or `NOT_CHECKED`) and never change the verdict.
The output names the reading in `checked_against`:
`{"checks": "aac-strict", "bundle_draft": "draft-mih-zhang-agent-disclosure-bundle-03"}`.
These are the only values today, and the set is closed; a new value is a new release note.
The posted revision of the draft is -03, and `verify --bundle` meets it for the empty-history Bundle (-03 §3.1):
a well-formed one is not `INVALID`. Its verdict is `INCOMPLETE` (exit 3, so a script that takes only exit 0 as clean still refuses it), the report carries `"history": {"state": "none", "since": "<checkpoint time>"}` (`since` only when the checkpoint's signature verifies), and the line a reader sees says "This file shows no history since <date>." (or "This file shows no history." for a Bundle with no checkpoint or no `cose`). A broken or null `cose`, or a root, certificate or disclosures on an empty history, still fails. A profile that pins a wording pack from before this release falls back to the built-in pack as a whole (`profile update --wording` pins the new one).
A parent-log-witness checkpoint that no key covers (`checkpoint_unverified`) makes the verdict `INCOMPLETE`, as it does in AAC's strict reading. `composed/v1` (below) is checked as -03 §8.2 describes.
Each member bundle of a `composed/v1` block carries the same `checked_against`.

It prints each claim's status and the bundle digest. A `composed/v1` extension is verified
(composed digest, each member, closure, joins) and counts toward the verdict, and so does a
`parent-log-witness/v1` chain, whose `withheld` result (no directory, no receipts) is shown
and does not gate; any other extension, and any countersignature, is listed as carried but not checked. Exit codes:

- 0: every claim passed;
- 3: nothing failed, but something is not shown (no checkpoint signature, an
  unsigned record, declared-missing citations);
- 1: a claim failed (an edited record, a signature that does not verify, a
  checkpoint field that differs from its signature).

<a id="mldsa-records-in-a-bundle"></a>
**ML-DSA records in a bundle.** A record signed with ML-DSA-65 or ML-DSA-87 is checked only under the public
keys you give, never under a key the bundle carries. Put the producer's public
key, a COSE_Key in hex, in `PRODUCER_COSE_KEY_HEX`:

```bash
capsulectl verify --bundle BUNDLE.json --trusted-cose-key "$PRODUCER_COSE_KEY_HEX"
capsulectl verify --bundle BUNDLE.json --profile NAME   # the profile's trusted_cose_keys
```

`--trusted-cose-key` repeats, and on `verify` it adds to the profile's
`trusted_cose_keys` (on `profile update` the same flag sets the whole list).
With `--profile` only the profile file is read; no store is opened. The keys
cover the bundle's composed members too. A record whose key you did not give is
not checked: if nothing else failed, the verdict is `INCOMPLETE` (exit 3) and
the error says how many signatures were not checked. A signature that fails
under its key is `INVALID` (exit 1).

**An extension this verifier does not read.** An extension kind that `verify --bundle`
does not interpret, such as a plugin's profile for its own records, is covered
by the bundle's integrity (editing it changes the digest) but not checked here.
Its `extensions` entry is `uninterpreted`, the verdict is the generic checks',
and the line printed with it, on any verdict and for the member bundles of a
composed bundle too, names the kinds: "Not checked here: KIND, which this tool
does not interpret; check these with the tool that defines them." Whatever
defines the extension checks it; a witness chain carried only in such an
extension adds no witness claim here. The neutral form of such a chain, a
`parent-log-witness/v1` extension (Evidence Bundle -03), is read: its
`extensions` entry carries a `parent_witness` object (status, findings, receipts
and, when it passed, the extent it covers, whole when `entries` equals `of`), and
a failing chain makes the bundle INVALID. Page writing (`bundle --html`,
`disclose --html`, `presentation build`) follows the same generic verdict, so
a page for such a bundle shows the uninterpreted content unchecked;
`presentation list` reads a bundle with capsule-viewer's own check, not this verdict.

**composed/v1.** A bundle carrying the `composed/v1` extension
(draft-mih-zhang-agent-disclosure-bundle-03 §8.2: one evidence set built from
several responders' answers to Evidence Requests) is checked too, through the
agent-action-capsule Go library (v0.7.0). Its `extensions` entry has `status`
(`pass`, `withheld` or `fail`) and a `composed` object reporting, separately:

- `composed_digest`: the digest recomputed from the block's declarations, the
  declared one, and whether they match;
- `members`: each member's `outcome` (`artifact`, `refusal` or `absence`),
  `body` (`carried`, `declared_missing` or `absent`), `digest` (`reproduced`,
  `mismatch` or `not_shown`), and, for a carried member bundle, `bundle`: that
  bundle's own full report (its own verdict and claims, never merged with the
  containing bundle's). A refusal's signature is checked in
  agent-action-capsule's carried signature profiles, with strict Ed25519 (a
  small-order key or R never verifies): `three-member-refusal/v1` when it carries
  `sig` and no `signature` (`sig` over the JCS of `issued_at`, `reason` and
  `request_digest`), `whole-refusal/v1` otherwise (`signature` over the JCS of the
  refusal without `signature`); the member's `refusal_signature` gives its `status`
  (`verified`, `invalid` or `signature_unverified`) and `profile`. A refusal that
  carries no signature, or a three-member refusal that also carries
  `policy_digest`, is `signature_unverified`, not failed, and the latter names no
  `profile`; a signature that does not verify is `invalid`;
- `composition_closure`: `pass`, `withheld` (`declared_incomplete`) or `fail`;
- `joins`: each join's `declared` and re-`derived` state and `result`
  (`derived_matches`, `join_state_mismatch` or `not_derivable`), with each
  member's value at each differing pointer on a derived mismatch;
- `corroboration`: per join, `redundant` (with `reason`: same observer, custody
  domain or key) and the report "redundant, not corroborating", `corroborating`
  (qualified `custody_declared`), or `not_applicable`.

A failed block or member bundle makes the verdict `INVALID`; a declared-missing
member, a non-derivable join or an unverified refusal signature makes it
`INCOMPLETE`. Composition closure covers the declared members only; it is not
completeness of participation.

**Witness receipts.** A checkpoint can carry witness receipts
(`checkpoint.witnesses`). With `--witness-directory WITNESSES.json` (capsule-evidence's
`witnesses.json` format: each row names a witness endpoint, its binding and its
keys), each receipt is checked against the signed checkpoint under its witness's
row by agent-action-capsule's witness receipt check, and reported under
`witnesses`:

- `pass`: it verifies under a key in the directory;
- `withheld`: the file carries none, it is a stub, the directory has no row for
  its witness, the row has no key or a key id that is not 64 lowercase hex
  characters, or the checkpoint itself did not verify;
- `fail`: it does not verify, or is malformed (each receipt needs non-empty
  string `ts_url` and `entry_hash`, standard base64 `receipt_b64`, and
  `leaf_index` and `tree_size`).

The CLI privileges no witness. Without `--witness-directory` no receipt is
checked, so receipts are `withheld`.

Each receipt also reports the time its witness signed, as agent-action-capsule
checks it: `registration_time` (seconds since the epoch, from the `iat` in the
receipt's protected header) and `key_id`, the directory key that verified it,
with `registration_time_text` saying it in words. A receipt that passed reports
the time its witness signed. One whose binding carries no reportable `iat` (a
Rekor entry, or a COSE Receipt with a missing or invalid `iat`) still passes,
with `registration_time: null` and `registration_time_reason` of
`binding_without_iat`, `iat_absent` or `iat_invalid`; a Rekor entry carries its
own signed integration time, which this field does not report. A receipt that
did not pass has no time, `key_id` is `null` and the reason is
`receipt_not_passed`. The time is when the witness signed; nothing checks it
against the current time or the checkpoint's `timestamp`, and neither stands
in for it.

All three bindings are checked: `cll` (`https://`), `rekor` (`rekor+https://`, a
Sigstore Rekor entry under the row's ECDSA P-256 key) and `scrapi`
(`scrapi+https://`, a SCITT COSE Receipt). The bundle draft defines no witness
member, so only a failing receipt changes the verdict; a file without one is
judged as before.

Its verdicts agree with capsule-evidence's offline bundle verifier, given the same
witness directory. Bundles from `capsulectl bundle` carry the checkpoint's
signed fields and `checkpoint.cose`, and each record's producer signature
inline.

`verify --history` also reads an `inference-service-history/0`, `/1` or `/2`
file, `{history, definition, request, reply}`, whose `history` and definition
`profile` name the same revision. Give the keys you accept with `--holder-key`,
`--log-key`, `--witness-key` and `--peer-key`; without a log key the History is
not accepted. The definition is the file's, so compare the report's
`detail.definition_digest` with the one you hold. An answer that publishes
`verdict_counts` is checked like any other: agent-action-capsule `go/v0.28.0`
reads that member for `artifact_form`, `units`, `labels`, `period_alignment`
and `period_floor`.

`verify --history HISTORY.json` checks a History at the Basic level of the
Personal-Agent History Profile v0 (`personal_history_basic/1`). The file is the
profile's one-file form: the definition, and each request and reply as carried.
It is checked offline, from the file alone, with agent-action-capsule's
evidence-interop/0 verifier and History evaluator:

- each reply's envelope properties, and whether the profile accepts it;
- the seven History properties (`definition_form`, `definition_binding`,
  `selection_coverage`, `single_signer`, `single_anchor`, `artifact_form`,
  `record_kinds`);
- for an accepted History, each selected deal's state, counted in deals.

`--holder-key` names a holder key you accept, obtained from the holder by
another channel; repeat it for each. Without one, no envelope passes
`responder_trust`, so no History is accepted. The output then names the key the
History is signed by, runs the other checks as if that key were trusted, and
exits 3. A History whose replies name no key at all exits 1. The output's members
come in the profile's display order.

The output starts with what a Basic History never establishes: any outcome,
that the selection is complete, that anything happened at a claimed time, and
who holds the key. It lists the checks that cannot run at this level: record
inclusion against the anchor, and whether the anchor is a witnessed tick. It
ends with the History's limits. The exit is 0 when the History is accepted, 3
when nothing failed but no holder key was given, 1 when a check failed or an
answer was not accepted, and 2 when the file is not a one-file History or the
flags conflict. A stapled commitment
(`evidence-commitment/1`) never answers a request of yours, so its verdict stays
`NOT_ACCEPTED`. On a staple the exit is 1 when a check failed or its evidence is
missing from the file (the findings list it), 3 when nothing failed but some checks could not run because a key was not
given (the line names them), and 3 when every check passes except
`request_binding` (`NOT_PRESENT`) and `caller_invariance` (`NOT_CHECKED`): the
card checks out but was not sent in answer to a request of yours.

### Find an advertised commitment before you ask or pay

A node that answers evidence requests may advertise one signed evidence
commitment (how to ask it, what it answers, its latest checkpoint and one
stapled `history_card/1` per stream) in a directory record (an Agentic Resource Discovery (ARD) file or a NANDA Index record), in an A2A Agent
Card or as a Nostr event.
`capsulectl commitment find` takes where you were told to look, fetches the
commitment octets and checks them with the rules of the carriers binding
(`spec/bindings/evidence-commitment-carriers-v0.md`, §6):

```
capsulectl commitment find --directory https://example.test/.well-known/ard.json --node-key HEX
capsulectl commitment find --a2a-card https://example.test/.well-known/agent-card.json
capsulectl commitment find --nostr-relay wss://relay.example --node-id HEX
capsulectl commitment find --file COMMITMENT.json
```

It trusts only the commitment's own bytes, never the carrier: a digest in a
directory or card entry that is not the octets marks a stale pointer and
changes nothing else, and the same commitment found through two carriers is
checked once. The report names each failed check (`commitment_signature`,
`key_id_spki`, `staple_digest`, `key_mismatch`, and so on) and, per node, the
commitment with the newest `issued_at` is the current one.

`--node-key` is the key you hold for the node, from the deal or request you
hold, never from a carrier. Without it nothing proves the commitment is the
node's, since anyone can sign a commitment for any node id: the verdict is
`KEY_NOT_BOUND` (exit 3), nothing is pinned and the endpoint the commitment
names is not contacted. With it, a valid commitment for the same node id under
another key is reported as `NOT_DESCRIBING` and does not change the verdict. A
node that names an `https:` endpoint with the `http` binding is asked for a
fresh `history_card/1`, which must be signed by `key_id` and extend the
checkpoint you hold for that stream (`--offline` asks nothing; a node that does
not answer, or refuses, leaves the stapled chains as the only check, and the
report says so). The verb reaches only public hosts and follows no redirect;
`--allow-private-network` lifts that for a node on your own network.

The report labels the node `witnessed since <time>` or `unwitnessed`;
`<time>` is when the last of its streams was first witnessed. The
label comes from the receipts you give with `--receipt`, checked under the
witnesses in your own `--anchor-witness-policy`; receipts the node staples
from witnesses you do not list count for nothing, and nothing the node says
sets the label. For an unwitnessed node `find` keeps the first checkpoint it
saw for each node key and stream (in `--pin-dir`, by default beside your
profiles; `--no-pin` keeps none) and fails any later answer that cannot prove
consistency to it; an existing pin is checked for a witnessed node too. A
stream missing from a later commitment is reported as dropped since the time
you pinned it, and a new one as new. `--refuse-unwitnessed` refuses a node no
witness in your policy vouches for; the default admits it, labelled. Finding a
commitment confers no trust, and no agent or install runs `find` on your behalf. The exit is
0 when the node is verified, 3 when nothing failed but no `--node-key` was
given, 1 when a check failed or nothing was found, and 2 when the flags
conflict.

### Publish your own commitment with its history card (`history_card/1` or `history_card/2`)

The seller's side of the same binding. `capsulectl commitment publish` signs one
`evidence-commitment/1` under your profile's own signing key and staples your
`history_card/1` to it. The card is the printed staple of a plugin's staple command
(`{derivation, staple: {request, reply}}`), and it must be signed by that same key:
one key stands behind the commitment and the card, and a card signed by another
key is refused. `history_card/1` lists every checkpoint, so a long log outgrows
it; `history_card/2`, whose size grows with the logarithm of the number of
checkpoints, is the bounded form for a long log. Staple it with `--derivation history_card/2`
on both the plugin's staple command and `commitment publish`: the commitment then
carries the /2 card, and its `answers.derivations` and the stranger tier of the signed
`disclosure-pack/0` policy name `history_card/2`. `capsulectl verify --history` and `commitment find` check a staple of either,
and for a `history_card/2` the card's checkpoint chain is agent-action-capsule's
`CheckHistoryCard2`.

```
# staple.json: the printed staple your plugin's staple command writes for history_card/1
capsulectl commitment publish --profile NAME --staple staple.json --community acme-loop \
  --binding acme/respond --commitment-uri https://seller.example/commitments/alder.json \
  --ard-entry listing.json --mailbox-key mailbox.key --nostr-relay wss://relay.example \
  --out ./draft
```

Without `--yes` this is a draft and nothing leaves your machine: `--out` receives
the commitment (`<node-id>.json`, the exact octets every digest covers; serve that
file at `--commitment-uri`), its signed `disclosure-policy/0`
(`policies/<node-id>.json`), your ARD entry, the A2A extension entry and the Nostr
announce event. `commitment find --file` accepts the commitment.

Once served or announced, the commitment is public: its history card lists every
checkpoint of your log, and `ask.nostr` names your mailbox key and relays.

Your listing is yours: `--ard-entry` is your own entry (`identifier`
`urn:air:<publisher>:...`, `displayName`, `type`, `url`, and anything else you
list). The verb adds `trustManifest.identity`, which names the same publisher
domain as the identifier (ARD §4.5.1), and the commitment pointer, and refuses an
entry whose identity names another domain. It does not prove you control the
domain.

Submitting needs your yes. `--yes` with `--to` names the carriers: `ard` merges
your entry into `--ard-file` (your own `/.well-known/ard.json`, created if absent),
`a2a` adds the commitment extension to your Agent Card file (`--a2a-card`), and
`nostr` publishes the announce event (kind 34700, signed by the mailbox key) to the
`--nostr-relay` relays. `--to` without `--yes`, or `--yes` without `--to`, is
refused before anything is written. The mailbox key is a separate secp256k1 key
(`capsulectl mailbox key new`), used only for Nostr: it is a route, never your
identity.

### Ask for evidence over HTTP

A responder that serves the HTTP API of Evidence Request -04 (agent-action-capsule
`spec/draft-mih-agent-evidence-request-04.md`, "HTTP API") can be asked where QUIC and
peer-to-peer are blocked. `capsulectl http ask` reads the responder's
`/.well-known/evidence-manifest` for the request URL (or take it with `--request-url`),
POSTs the request file's exact bytes as `application/json`, and writes the reply to `--output` (a file that must not exist yet).
It honours the system proxy variables (`HTTPS_PROXY`, `NO_PROXY`). JSON only: `request --response`
reads JSON.

```
capsulectl http ask --request request.json --origin https://seller.example --output answer.json
capsulectl request --response answer.json --for REQUEST_RECORD_ID --responder-key HEX --responder-checkpoint-key HEX
```

Only a 200 whose `Content-Type` is exactly `application/json` and whose body is an envelope or a
signed refusal is a reply (`status: answered`). Everything else, a proxy's 403 or 407 page, a
500, a 200 error object, a closed connection, is `status: pending`: it is never recorded as a
refusal, and the request stays pending until its deadline, when you record
`request --absent-until`. A reply that arrived but fails the reply rules is `status: invalid_reply`
and is saved; it is not an absence.

A 202 defers the answer: `http ask` prints the `location`, and `http poll --request request.json
--location URL --output answer.json` reads it once. Read it once after the deadline and before recording an absence:
a reply there is the outcome of the exchange. Plain `http` and private hosts need
`--allow-private-network`; a configured proxy is always reachable.

A responder that requires requester authentication (Evidence Request -04, "Requester
Authentication") needs a signed request. Add `--signing-key-file SEED_FILE` to `http ask` and
`http poll`: the Ed25519 seed `capsulectl key generate` writes (a file, not a hex key). It is the
requester's own key, not the profile's: the responder is told your identity by the `keyid` (the public
key in hex) and decides whether to answer a key it knows. The POST carries an RFC 9421 HTTP Message
Signature over `@method`, `@target-uri` and `Content-Digest`; the poll's status GET carries one over
`@method` and `@target-uri`, under the same key. A signed request must carry a `nonce`: add a `"nonce"`
member (any fresh string) to the request JSON, and `http ask` refuses one without, before sending.
The signature and `Content-Digest` are headers of that one request, never part of the request file or
its digest. `http ask` follows no redirect and no `Location`, and the poll's signature goes only to the
`--location` you name. A 401, 403 or 407 is still not a reply, and without the flag nothing is signed.
Through a gateway that answers the POST with a 202, a requester signature reaches the responder only if the
two agree on how the gateway checks it; the draft does not define that.

`http poll --wait` reads the status resource until the window closes instead of once. The window is the
request's deadline, or `--window-end` for a request without one (`--wait` is refused without a window).

- It never reads before the time a `Retry-After` states, and without one it backs off exponentially with
  jitter. `http ask` prints a 202's `retry_after` as a time (even when the responder sent seconds); a
  separate poll takes it as `--not-before TIME`.
- It makes at most `--max-retries` reads that find nothing yet (default 8). A dropped connection before the
  window closes counts as one of them and is retried.
- The final read is sent just after the window closes, whatever `Retry-After` says, and a reply that first
  arrives there is saved.
- A reply stops the wait. So does a status that is not a reply (a 401, 403 or 404), and a run stopped before
  the window closes tells you the final read is still due: record `request --absent-until` only after it.

```
capsulectl key generate --output requester.seed
capsulectl http ask --request request.json --origin https://seller.example --signing-key-file requester.seed --output answer.json
capsulectl http poll --request request.json --location URL --wait --not-before RETRY_AFTER --signing-key-file requester.seed --output answer.json
```

### Ask for evidence over a Nostr mailbox

A node with no listener of its own can still be asked: its commitment names a Nostr
mailbox (`ask.nostr`: a mailbox key and the relays it reads). `capsulectl mailbox` carries
the request and the answer over it, as `spec/bindings/nostr-mailbox-v0.md` describes. It
only moves bytes: it signs no evidence and decides nothing about what is answered. The
answer is the plugin's own (`deal respond` for a deal profile) and is signed by the
responder's key, so the request digest and the signature are the same over a mailbox as
over a file.

The request is a file of request octets: the digest is over exactly those bytes (a
trailing newline counts). For the History card (`standard_history/1`) a `deal` profile serves:

```
{"coverage":{"expected_pin":"CHECKPOINT_DIGEST"},"deadline":"2026-11-18T12:00:00Z","derivation":"standard_history/1","nonce":"A_FRESH_NONCE","profile":"evidence-interop/0","subject":{"full_history":null}}
```

Asker:

```
capsulectl mailbox ask --commitment seller-commitment.json --node-key SELLER_KEY_HEX --request request.json
capsulectl mailbox poll --commitment seller-commitment.json --node-key SELLER_KEY_HEX --request request.json --request-event EVENT_ID --output answer.json
```

`answer.json` is the signed answer, exactly as the responder wrote it. Check it with
`verify --history` (give it the request and the answer as `{"history": "standard_history/1",
"request": {"media_type": "application/json", "octets_text": REQUEST_TEXT}, "reply":
{...}}`; `"standard_history/3"`, `"standard_history/4"` and `"standard_history/5"` are read too, under the same envelope checks; `/3` and `/4` are deprecated in favour of `/5` (agent-action-capsule#708)), or record it
with the verb of the profile that sealed the request (`request --response`).

Responder:

```
capsulectl mailbox key new --output mailbox.key        # once; its public key goes in the commitment
capsulectl mailbox inbox --mailbox-key mailbox.key --nostr-relay wss://relay.example --out-dir inbox
capsulectl deal respond --profile NAME --request inbox/EVENT_ID.request --requester WHO --output answer.json
capsulectl mailbox reply --mailbox-key mailbox.key --event inbox/EVENT_ID.event.json --reply answer.json
```

Over a mailbox nobody is authenticated: a carriage key is not a requester identity (binding §3).
`--requester` is who your policy takes the asker to be; a deal profile requires it, and it names who
the answer is shared with.

`mailbox ask` takes the mailbox only from a commitment that verifies (the carriers
binding's V0 to V4; a commitment file has no carrier form, so V2 to V4) and is under `--node-key`, the key you hold for the responder from the
deal or request you hold, never from a carrier: a commitment under another key is a route to
whoever holds that key. It publishes the request under a fresh carriage key to every relay
the commitment names, and needs at least one to take it. `mailbox poll` accepts a reply
event only after the binding's checks: it names this request event, carries the request's
media type and is signed by the mailbox key (the binding's checks 1 to 7), or it passes checks 1
to 4 and is a reply by content that the responder's own key signed for this exact request. An answer that is not bound to this request's digest (and
so its nonce), or is signed by another key, is listed under `rejected` and never written. It
prints `answered`, `pending` or `absent`: the wait closes at the request's `deadline`, judged
by your own clock when you poll; a reply that arrives after is kept in `--output` and marked
`late`, and `route` is the `nostr:` address to record an absence with. Set a `nonce` in the
request: two requests with the same octets have the same digest.

A relay a commitment names is a `wss://` address; by default the verbs reach it over the public internet. A relay you run on
your own network under the name a commitment gives it is reached with `--relay-map
wss://name=ws://127.0.0.1:PORT --allow-private-network` (on `mailbox ask`, `poll`, `inbox`,
`reply` and `commitment publish`); a `ws://` address is refused on a public host.

The events are not encrypted: a relay, and anyone who can read it, sees the request, the
carriage keys, the timing and the answer. Do not use a mailbox for an exchange whose subject,
timing or parties you would not publish: v0 has no encryption (binding §8), and an authenticated
relay still shows everything to its operator. An answer you give only to a signed ask (a
`standard_history/1` card, say) is public once it is on a relay others can read. `mailbox inbox` writes a request only when its event id and
signature verify and it is a conforming evidence request, and `mailbox reply` answers a request
event once.

### Example: publish a checkpoint to the witness and confirm it landed

`witness.agentactioncapsule.org` is a public witness (a transparency service);
its `POST /checkpoints` route countersigns a signed CLL checkpoint and
returns a receipt. Configure the witness on the publishing profile. Two distinct
keys are involved: your own checkpoint signer (its public key must be pinned in
`--checkpoint-trusted-key`, mirroring producer trust) and the witness authority
key (`--checkpoint-public-key`). The witness key must be **independently
provisioned** and pinned out of band; do not trust a key merely because the same
host serves it (`GET /anchor/authority-pubkey` is a distribution convenience, not
a trust root: fetching a receipt and its verification key over one untrusted
connection establishes nothing).
A witness directory (the `witnesses.json` format) is one such out-of-band
source: an Ed25519 witness's `key_ids` entry is its raw public key in 64 hex,
which is exactly the `--checkpoint-public-key` value. The endpoint and its key
are set together: `profile create`/`update` refuse an endpoint without a
well-formed key (rather than saving a profile whose every witnessed checkpoint
would fail), and `doctor --check-witness` reports a missing or malformed key as
a failure.

```bash
chmod 600 /protected/checkpoint-seed.hex

# One-time: add checkpoint signing and the witness target to an existing profile.
./capsulectl profile update \
  --profile evaluations \
  --checkpoint-signing-key-file /protected/checkpoint-seed.hex \
  --checkpoint-trusted-key <your-checkpoint-public-key-hex> \
  --checkpoint-endpoint https://witness.agentactioncapsule.org \
  --checkpoint-public-key <pinned-witness-authority-public-key-hex>
  # add --checkpoint-token-env WITNESS_TOKEN only if the service requires a bearer token

# Cut a checkpoint at the current MMR tip; record the returned MMR size.
./capsulectl cll checkpoint create --profile evaluations
# => {"spec_version":"capsule-cli-result/v1","checkpoint":<MMR_SIZE>,...}

# Submit that checkpoint to the witness and verify the returned receipt.
./capsulectl cll checkpoint publish --profile evaluations --checkpoint <MMR_SIZE>
```

The checkpoint identifier is the **MMR size** printed by `create`, not an entry
count. Configure the witness on the profile *before* the checkpoint is first cut:
`create` only enrolls a witness row for the checkpoint it actually cuts, so if the
log tip was already checkpointed (for example by an earlier `create` without a
witness), `create` returns that existing checkpoint without a row for this
service and `publish --checkpoint <that size>` then reports not-found (exit 1).
In that case append a new entry and `create` again so a fresh checkpoint carries
the witness row. `publish` submits the exact signed checkpoint, then cll-go verifies the
returned receipt against the pinned witness key and persists it. Delivery is not
"witnessed" merely because the HTTP call returned 200: a receipt that fails
verification, or a non-receipt response, leaves a durable retry row instead of a
success, and service bodies, URLs, and credentials are suppressed from errors.
Exit 4 (`pending`) means delivery is still in flight; re-run the same command to
continue. Byte-identical resubmission is idempotent on the service, and rotating
the endpoint or key cannot redirect an existing delivery.

Confirm the checkpoint is on the service with no further network call:

```bash
./capsulectl cll checkpoint status --profile evaluations --checkpoint <MMR_SIZE>
# => {"spec_version":"capsule-cli-result/v1","state":"verified","attempts":...,"receipt":{...}}
```

`status` re-verifies the persisted receipt (witness signature, pinned witness
key, log ID, and MMR size) from the CLL witness row, so `"state":"verified"` is
evidence the witness stamped this exact checkpoint rather than a cached success
flag; it reads `pending` before a verified receipt and `failed` after a permanent
rejection. A read-only profile that carries the endpoint and pinned witness key
(but no checkpoint signing key) can run `status`; only a profile with checkpoint
signing can `create` and `publish`. The receipt proves external registration of
the checkpoint statement; it does not by itself establish trusted time or stream
continuity. A verified `status` or `publish` result also carries the receipt as
a `checkpoint.witnesses` entry under `witness` (`ts_url`, `entry_hash`,
`receipt_b64`, `leaf_index`, `tree_size`), whose `ts_url` is the profile's
endpoint and so names the binding.

#### A SCITT SCRAPI witness

`--checkpoint-endpoint scrapi+https://host` names a SCITT Transparency Service
as the witness instead: `publish` registers the signed checkpoint statement,
byte for byte, with its `POST /entries` route (draft-ietf-scitt-scrapi) and
keeps the COSE Receipt it returns. That Receipt's leaf is SHA-256 of the
statement, the checkpoint's anchor digest, so it is the Receipt
agent-action-capsule interop profile v1 §6.2.2 (`anchor_witnessed`) checks; a
`cll` witness Receipt covers a different leaf and does not pass that check.
`publish` and `status` verify the Receipt with that check under
`--checkpoint-public-key`, the service's Ed25519 key. Registration sends the
checkpoint statement to that service, so capsulectl registers only with the
SCRAPI witness the profile names and has no SCRAPI witness of its own.

## Output and known limitations

A result is one JSON object on stdout:
`{"spec_version":"capsule-cli-result/v1",...}`. Not every successful command
prints one: `bundle` and `disclose` print the Evidence Bundle itself, or nothing
with `--out`; `permalink` prints a URL; `contract validate`, `contract diff`,
`discover` and `map` print text by default; and a plugin's command prints
whatever the plugin prints.
Diagnostics never expose raw driver/config/service errors. Exit codes: 0 success,
1 operational failure or a failing verdict (an invalid document or bundle, a breaking contract diff, a command that `record action` ran and that failed), 2 invalid input/profile, 3 partial verification (also a `plugin install` that put the plugin in place but could not confirm it is durable), 4 durable delivery pending (also a `record action` command that ran but whose record is not sealed yet; do not run it again),
5 frozen input/target conflict, 6 alarm (a monitor such as `deal canary watch`), 7 paused for the user (a step that needs the user's approval first), 8 refused by the check
(`record action` ran nothing). A plugin's command that exits on its own keeps the
plugin's exit status; one that is killed or cannot start exits 1. Inspect the exit code, not only a result object.
Verification lists passed/not-performed checks instead of calling all evidence valid.

Only `store init` calls CLL `Init` and provisions selected library schemas.
Other commands call CLL `Open`, which does not execute DDL or insert metadata.
Read-only profiles allow artifact reads, CLL listing, checkpoint status, and
offline verification; write commands fail before connecting. Missing storage
is an error, never a reason to initialize implicitly.


The pinned CLL dependency allows unrelated application tables to coexist.
It still validates actual CLL state and does not migrate or remove old tables.

The book verbs place records in a period by the book's commit time, which
never goes backwards. When this machine's clock falls behind the book's last
record by less than the profile's `clock_tolerance` (default 5m, at most 1h),
new records are committed at that last time instead, so a record appended up
to an hour before a period ends can be counted in the next period's Close. A
period that such records would leave without any exchange is refused rather
than closed with zero tallies; close the next period with `--since-last` to
count them. A larger gap refuses writing until the clock passes the book's last
record, or until a new log is started.

Checkpoint service success conformance, broad fault-injection coverage and peer
review status are tracked in the implementation handoff, not implied by compilation.
Automated tests use isolated local services, never production.

## Tests

```bash
go test ./...
go vet ./...
go test -race -timeout=15m ./...
```

The repository is one module; the first-party plugins test in their own
repositories (capsule-cli#326).

Tests use only local files and loopback, and testify assert/require with the real
emitter/artifact/CLL libraries. Never point them at production. The MySQL and
PostgreSQL storage tests run in capsule-evidence, which owns the storage.

## Continuous integration

Run `make test` for the complete suite, under the race detector and then every
case without it. It needs Chrome or Chromium, for the page tests
(`CAPSULECTL_CHROME` names one; otherwise the first of `google-chrome`,
`chromium` or macOS's Google Chrome found); a missing Chrome fails the run rather
than skipping those tests, while a plain `go test ./...` without
`CAPSULECTL_CHROME` skips them.

GitHub Actions runs on pull requests, pushes to `main` (except ones touching
only `docs/design/`), a 06:00 UTC nightly, with manual dispatch also available.
It checks formatting, module-file consistency, vet, and the CLI build. It also
builds the report above and opens its page in headless Chrome
(`scripts/check-html-render.sh`): the page must render the report and say it
verified, and a copy with one payload edited must say it failed. The
committed presentation fixtures, deal copies among them, are verified offline
with the core alone (`TestPresentationFixturesVerifyOffline` in `presentationplugin/`); the deal
plugin's own checks of a shared copy run in its repository. Every case runs
without the race detector on every run, and under the race detector on pushes
to `main`, the nightly and manual runs, not on pull requests. Locally,
`make check` runs every pull request job except the capsule seal, and both test
passes. No production credentials or database tunnels are used.

The artifact storage SDK is maintained and tested separately in
[capsule-evidence/go](https://github.com/action-state-group/capsule-evidence/tree/main/go), whose CI
sets `CAPSULE_STORAGE_TEST_DSN` for its own isolated MySQL integration tests, and the
core's tests, MySQL and PostgreSQL ones included, run in capsule-evidence too.
CLI CI tests integration with the SDK version pinned in `go.mod`.

## GitHub Action: seal a capsule per pull request

`action.yml` at the repository root is a composite GitHub Action, `Seal PR
Capsule`. On a `pull_request` event it builds one capsule from public PR
metadata, anchors it to the free public witness, and posts the `capsule_id`
as a PR comment. It seals — it never gates the PR; a red checkpoint does not
fail the build (see "Failure behavior" below).

**What goes into the capsule, and what never does.** The capsule records:
repo, PR number, head SHA, the PR author's declared GitHub login, and three
sha256 digests — of the PR diff, of the CI jobs' conclusions, and (only if
the PR author opted in) of a prompt. It never records the diff text, PR body,
prompt text, or CI log output — those are digested on the runner by
`scripts/pr-capsule-request.sh` and only the digest crosses into the sealed
Capsule, the witness submission, or the PR comment. See "No text leaves the
runner" below for how that boundary is enforced, not just intended.

**Declaring an agent/model (self-attested).** A PR author who wants the
capsule to record which agent/model produced the change opts in with an
HTML-comment block anywhere in the PR body:

```
<!-- capsule-declare
agent_provider: anthropic
agent_model: claude-sonnet-5
prompt_digest_sha256: 3b1f4e...   (64 hex chars; compute this yourself, e.g.
                                   `sha256sum prompt.txt`; the prompt itself
                                   is never sent anywhere by this action)
-->
```

All three fields are optional and independently unverified — they are the PR
author's own claim, carried through as declared. This is not a gap the action
fails to close: the sealed capsule's own `assurance.attestation_mode` field
reads `self_attested` whenever no stronger (compute-attested or countersigned)
evidence is bound in, so the grade is legible in the capsule itself, not just
in this README. A PR with no `capsule-declare` block seals with no `model`
field at all — an ordinary human-authored capsule.

**Configuring the Action.** Six repository settings are required — none of
them are read by this action from anywhere at run time; an operator with repo
admin access provisions them once:

| Name | Kind | What it is |
| --- | --- | --- |
| `CAPSULE_PRODUCER_SIGNING_KEY` | secret | hex Ed25519 seed, `capsulectl key generate` |
| `CAPSULE_PRODUCER_TRUSTED_KEY` | variable | the matching public key, `capsulectl key show-public` |
| `CAPSULE_CHECKPOINT_SIGNING_KEY` | secret | hex Ed25519 seed, a second `capsulectl key generate` |
| `CAPSULE_CHECKPOINT_TRUSTED_KEY` | variable | the matching public key |
| `CAPSULE_WITNESS_PUBLIC_KEY` | variable | the witness authority's public key — see "Pinning the witness key" |

The producer and checkpoint keys are two distinct keypairs (mirroring
"Checkpoints and verification" above): the producer key signs the Capsule
itself; the checkpoint key signs the CLL checkpoint submitted to the witness.
Public keys are not secret — they are repository *variables*, not secrets;
only the two seeds are secrets.

**Pinning the witness key.** For the GitHub Action, the default `witness-endpoint` is the free public
instance, `https://witness.agentactioncapsule.org`. Its authority key is
published at [`/.well-known/did.json`](https://witness.agentactioncapsule.org/.well-known/did.json)
and its `key_id` at [`/health`](https://witness.agentactioncapsule.org/health) —
but per "Checkpoints and verification" above, fetching a key from the same
host it will verify against is a convenience, not a trust root. Confirm the
key out of band (e.g. against the `capsule-anchor` operator, or a second
independent fetch from a different network) before setting
`CAPSULE_WITNESS_PUBLIC_KEY`. Observed 2026-09-22: `key_id 19a9ab3e02fad55c`,
JWK `x` `ObtlTJ3Ar-HA7e8N7_qmkJm4UYg2ybom4EkVNYQPlrU` (base64url Ed25519), hex
`39bb654c9dc0afe1c0edef0deffaa69099b8518836c9ba26e0491535840f96b5` — reconfirm
before pinning; a stable key rotates rarely, but "observed once" is not
"independently pinned."

**Adopting this in another repo.** `examples/adopt-seal-pr-capsule.yml` is a
copy-paste template. `needs:` only resolves jobs within the same workflow
file, so the seal job must live in (or be added to) whatever workflow already
runs your PR checks — it cannot react to a separate CI workflow without a
`workflow_run` trigger, which this v1 does not implement.

**Verifying a PR capsule.** The PR comment names the `capsule_id`; the
capsule's Class-1 payload and full artifact record are also available as this
action's own outputs (`capsule-path`, `artifact-path`) for the run that sealed
it. Two ways to verify, both offline once you have the bytes:

```bash
# Class-1: recompute capsule_id from the payload alone (agent-action-capsule's own tool).
agent-action-capsule verify capsule.json

# Full chain: producer signature + trust + bound artifacts (this repo's own tool).
capsulectl verify --profile <a profile pinning the producer key> --capsule artifact.json
```

A tampered capsule — any single byte changed in `capsule.json`, including one
hex character of a digest reference — fails both: `agent-action-capsule
verify` reports `capsule_id_mismatch` because JCS-canonicalizing the changed
payload no longer reproduces the carried `capsule_id`, and `capsulectl verify`
reports `capsule_and_artifacts: failed` for the same reason plus a producer
signature that verified over the original bytes, not the tampered ones.

To confirm the witness anchor independently: `capsulectl cll checkpoint
status --profile <profile with the checkpoint keys and endpoint configured>
--checkpoint <mmr_size>` re-verifies the persisted receipt against the pinned
witness key — not merely a cached "200 OK".

**Scope (v1).** Each run seals against a fresh, ephemeral local log — there is
no cross-run continuity or durable per-repo CLL; every PR's checkpoint is a
size-1 (or few-entry) tree witnessed independently. That is sufficient for
"one capsule per PR, anchored, externally checkable" but is not the same
guarantee as a continuously-appended log. Fork PRs are not sealed: GitHub
withholds repository secrets from a fork's `pull_request` event, so there is
no signing key to seal with; this is a documented gap, not a silent one.

**Failure behavior.** The action's own steps fail closed (missing/invalid
input, sealing error) but the seal job does not gate the PR — it seals
evidence about the PR, including a failing PR; it is not itself a required
check. If the witness checkpoint does not reach `verified` (network partition,
witness downtime), the script exits 4 and the capsule is still sealed and
locally verifiable — it is simply not yet anchored.

The request is deterministic in everything but wall-clock: `Timestamp` is the
head commit's own commit time (not the time the action ran), so re-running the
workflow for the same head SHA with unchanged CI job conclusions reproduces
the identical `capsule_id` and is a true retry of the same checkpoint, not a
new capsule — `publish` (see "Publication and recovery" above) is
identity-idempotent on that ID. If a re-run's CI conclusions differ from the
first run's (a flaky test now passing, say), that is new evidence, so it
correctly seals as a *different* capsule with its own PR comment — this is by
design, not a rare edge case to work around.

**No text leaves the runner — how this is enforced, not just intended.**
`scripts/pr-capsule-request.sh` pipes `git diff` directly into `sha256sum`
without ever assigning the diff to a shell variable; the PR body is read only
through the `<!-- capsule-declare -->` block's three named fields, never
digested or stored as a whole; CI results are passed in as job-name to
conclusion pairs (`ci-jobs-json`), never as raw log output. Every value the
action receives from the caller's `github` context flows through a step
`env:` mapping, never inline `${{ }}` interpolation inside a `run:` script —
the pattern GitHub's own docs warn is a script-injection vector when a
PR title or body is spliced into shell text directly.

## Read a ledger

A `ledger` profile reads a ledger: one CLL log and one artifact store of the same
name in one database, as capsule-evidence writes it
([ledger format](https://github.com/action-state-group/capsule-evidence/blob/main/docs/ledger.md)).
It is read-only and needs no producer or checkpoint key.

```sh
# A directory holding ledger.db (its name is always `seal`).
capsulectl profile create --name led --type ledger --ledger ./capsule-ledger

# A MySQL or PostgreSQL ledger: its name, and a URL with no user or password.
# The --mysql-* flags name the credential for either server.
CAPSULE_LEDGER_PASSWORD=... capsulectl profile create --name led-db --type ledger \
  --ledger postgres://db.example/ledgers --log-id orders \
  --mysql-user reader --mysql-password-env CAPSULE_LEDGER_PASSWORD

capsulectl verify --profile led
capsulectl cll list --profile led
capsulectl get --profile led --capsule-id ID
```

`--mysql-user` and `--mysql-password-env` or `-file` name the database credential
for either server, and a server ledger needs both. Select-only credentials are enough. TLS is verified unless the
URL says `tls=false` (MySQL) or an `sslmode` other than `verify-full`
(PostgreSQL).

`verify` grades each entry by its record's class. An entry is not reported as
changed merely because it is unsigned or nothing here can read it: that exits 3
(could not check) at worst. The exception is an ML-DSA record whose stored key
was purged and whose signer is not listed, which exits 3 (below). Only a signed
capsule counts as verified evidence: `records_passed` counts those, and
`not_verified_evidence` counts the `unsigned_capsule` and `entry` records apart,
with how many passed their checks (`checks_ok`). Padding records are counted
under `entry`. A log entry with no record, a record that does not match its id,
or a checkpoint stamp whose signed statement does not hold exits 1.

A profile with either `--trusted-key` or `--trusted-cose-key` admits only the
signers it names, `--trusted-cose-key` naming the ML-DSA ones: a record signed
by any other key could not be checked, and `get` refuses it. With neither, any
signer is admitted. An ML-DSA record names its key only by thumbprint, so the
reader resolves it with the public key the ledger stored beside the record; that
key authorizes nothing. A stored key that does not verify its record exits 1. If
the stored key was purged, only a listed key can resolve the signature. Without
one the record exits 3 (could not check), since nothing is held against the
signature
([capsule-evidence#881](https://github.com/action-state-group/capsule-evidence/issues/881)),
and `get` refuses that purged-key record too. Every command that writes,
`cll checkpoint` and plugin commands are
refused on a `ledger` profile, except a plugin whose handshake declares
`ledger_offline` ([docs/PLUGINS.md](docs/PLUGINS.md)).

## Artifact-only and CLL-only profiles

The profile format is unchanged. An artifact namespace enables artifact storage;
a log ID enables CLL. Configure either or both. Existing profiles retain both.
Only filled fields are validated when loading; each command requires its own
facilities. `publish` requires both, and `store init` initializes only the
configured facilities. `seal` and offline verification do not open storage.

```bash
# Add your storage flags to each create command: --type sqlite --sqlite-path FILE,
# --type jsonl --jsonl-path DIR, or --type mysql with its host/database/credential flags.
capsulectl profile create --name artifacts --namespace example-investigation --log-id '' ...
capsulectl profile create --name ledger --namespace '' --log-id investigations ...
```

The namespace defaults to `capsule` for backward compatibility; explicitly
clear it with `--namespace ''` for a CLL-only profile. `cll append --capsule`
verifies the supplied raw SDK record; when no artifact namespace is configured,
it appends only the ID and leaves artifact retention to the caller. It does not
provide a backup of the Capsule or originals. With both facilities configured,
it persists the verified record before appending. The CLI does not bind a
namespace to a log: a caller must select the same namespace it wrote with to
retrieve those artifacts, while CLL-only readers need only the log.
