# Releasing capsulectl

How a release is cut, approved, verified and shipped. Releases are numbered `vX.Y.Z` (`v0.1.1`,
`v0.1.2`, ...); the examples use `vX.Y.Z`. Releases up to `v0.1.0-rc54` were pre-releases
(`v0.1.0-rcNN`); a pre-release follows the same steps. This is the procedure the rc9 and rc10 cuts
followed, written down once and generalised. The tag runs
[`release.yml`](../.github/workflows/release.yml), which runs
[`scripts/release-build.sh`](../scripts/release-build.sh). What each release proves, and how an
outsider checks it, is in [RELEASE-TRANSPARENCY.md](RELEASE-TRANSPARENCY.md). This page does not
repeat either; it says what to do, and in which order.

> **The plugins and skills a distribution installs ship from their own repository's release,
> built against this one** (capsule-cli#326). Plugins that ship together from one release are
> built, pinned and verified from that one release. A plugin release that users install
> needs a `go.mod` that requires the capsule-evidence capsulectl core they install beside; that repository's own release procedure
> governs it.

**Provenance.** This is the rc10 cutover procedure, generalised. The verification standard is the
one the rc9 and rc10 cuts used.

## What ships

**The shipping unit is the release triple, not the tag.** It has three parts:
1. capsulectl's plugin binaries and their release assets (no capsulectl core: that is capsule-evidence's own release, and every plugin reports the core it needs);
2. the plugins and skills the distribution installs, each from its own repository's release
   built against the capsule-evidence capsulectl core release this repository's `go.mod` pins;
3. the companion plugin and skill, if you serve them.

GitHub Releases is the install source: installs resolve the latest published full release. A release
is shipped when its tag is published on GitHub Releases, each plugin is released against it, and the
checks in steps 4 and 7 pass. The install page on actionstate.ai is at most a mirror that follows
the latest release; it is not part of shipping and nothing here waits for it.

| Part | Where it comes from | What is verified |
| --- | --- | --- |
| Plugin binaries (linux/amd64, linux/arm64, darwin/arm64), `SHA256SUMS`, the attestation bundle | the release workflow, on the tag | `SHA256SUMS`, the build attestation, the `version` and `core_version` a plugin reports |
| Each plugin and its skill (plugins released together share one release and one `go.mod` pin) | the plugin repository's release whose `go.mod` requires the same capsule-evidence core | its own `SHA256SUMS` and attestation; the plugin's handshake reports that core's version as `core_version` |
| The companion plugin and skill, if you serve them | their own release, built separately | their own published SHA-256 files, served byte for byte |

## Before the tag

The checks before the tag are lettered A to C; the release steps after them are numbered 1 to 8.

A. **Everything the tag must carry has merged.**
   - If the companion plugin embeds definitions this release depends on, their inputs are final
     first. A plugin that embeds a digest re-cuts when that digest moves.
B. **CI on `main` is green.** In particular, these jobs block a release:
   - `report page renders and checks itself`: the shipped page renders and verifies its own
     bundle.

   `quality` and `test` must be green too. (`seal-pr-capsule` runs on pull requests only, never on
   `main`, and is skipped for Dependabot pull requests.)
C. **The CHANGELOG is cut at the tag.** In the pull request that becomes the tagged commit, first
   run `python3 .github/changelog_fragments.py fold` (it appends the pending `changelog.d/`
   fragments to `## Unreleased` and deletes them), then move
   everything under `## Unreleased` under a new `## vX.Y.Z` heading. Leave `## Unreleased`
   empty. A version shipped without this leaves its changes under Unreleased. Then the release
   state has to be rebuilt from the tags (`git log vPREV..vX.Y.Z`).

## The release set

`release-set.pin` names one release set (the versions of the shared components that belong together) by number and manifest
digest, and `release-set-pins.json` lists where this repository holds each of the four shared components' Go modules it
builds with. [`scripts/check-release-set.sh`](../scripts/check-release-set.sh), run by CI's `quality` job and by
`make check` (so both need network access to github.com), fails when one of those modules in `go.mod` is older than the set's
version, replaced, not a version, or a commit that is not on that module's `main`, and when an install file takes a moving
reference. A newer released tag or merged commit passes: capsule-cli is itself in the set, so it may move to a newer module
version before a set that carries that version exists. Moving to the next set is an edit to `release-set.pin` once that set
is published.

## Who releases

**The release reviewers are Ethan Zhang (@ethanyzhang) and Steven Mih (@StevenMih).** Either may
cut a release. Steps marked "reviewer decision" are taken only on a release reviewer's go; every
release is one.

**Every release run is approved in GitHub.** Pushing a tag starts
[`release.yml`](../.github/workflows/release.yml), which waits in a deployment environment until a
reviewer approves it. Nothing is built or published before that.

| Tag | Environment | Who may approve the run |
| --- | --- | --- |
| a full release (`v0.1.1`) | `release` | either reviewer, including whoever pushed the tag |
| a pre-release, with a hyphen (`v0.1.0-rcNN`, `v1.0.0-beta1`) | `release-candidate` | either reviewer, including whoever pushed the tag |

From v0.1.1 (2026-11-27), whoever pushed a full release's tag may approve its run.

**A reviewer's coordinating agent may approve the run.** From v0.1.1 (2026-11-27), a release
reviewer may have their coordinating agent approve a release run on the reviewer's go for that
release, with the reviewer's own GitHub credentials. GitHub cannot tell that approval from the
reviewer's, so the agent records it: the release issue names the run, who gave the go and the date.
No other agent approves a run: any other agent may cut the tag only on that go, watch the run and
report that it waits, and no other agent asks for credentials or a token with which it could approve.

## The cut

1. **Tag** (reviewer decision). On a fresh `main`, fetch, fast-forward, and tag the merge commit
   that carries the CHANGELOG cut (step C).

   ```sh
   git fetch origin && git checkout main && git pull --ff-only
   git rev-parse HEAD      # the merge commit to tag: record it
   git tag -a vX.Y.Z <merge-commit> -m "capsulectl vX.Y.Z" && git push origin vX.Y.Z
   ```

   Only maintainers and admins can create a `v*` tag, and nobody can move or delete one once it is
   pushed (the tag rulesets under [Repository settings](#repository-settings)). Check the tag
   name and commit before pushing: a wrong tag stays, and the fix is the next version.
2. **Approve the run** (reviewer decision). Open the run (Actions, Release, the run for the tag),
   check that its tag and commit are the ones recorded in step 1, and approve it under "Review
   deployments".
3. **Release CI is green.** It builds (and refuses a `go.mod` pin on a capsule-evidence commit, which is no
   capsulectl release), checks the `version` and `core_version` a plugin reports, attests the
   plugins, and publishes the release (a pre-release for a tag with a hyphen).
4. **Verify from the downloaded assets, not from the build.** In an empty directory:

   ```sh
   V=vX.Y.Z; R=action-state-group/capsule-cli
   gh release download "$V" --repo "$R"
   sha256sum -c SHA256SUMS
   for f in capsulectl-*-"$V"-*-*; do
     gh attestation verify "$f" --bundle "capsulectl-$V.sigstore.json" --repo "$R" \
       --signer-workflow "$R/.github/workflows/release.yml"
   done
   ```

   Record the tag, its commit, each plugin's SHA-256 and the attestation bundle's. Mirrors and the
   companion releases compare against these values, not against a build. Each
   plugin and skill is verified the same way from its own release (that repository's release
   procedure).
5. **Publish the reviewed release notes, the upgrade note and security first.** When the release
   cannot be undone on an existing store, its upgrade note opens the notes: it is what a reader
   must act on before installing. A fix that changes what verification accepts or what a record
   discloses comes next, or opens the notes when there is no such upgrade note. Then come
   behaviour and wire changes, migration, what is new, fixes, dependencies, and the verify
   commands. The notes are reviewed before they are published.

## After the tag

6. **Release each plugin against the core this release pins** (in its own repository: bump `go.mod` to that capsule-evidence capsulectl tag, merge, tag), and **re-cut the companion plugin and skill, if you serve them,** from their own
   source. Publish
   each release's `.sha256` files with it, unregenerated, so anything that mirrors it can compare them
   byte for byte.
7. **Confirm the triple on GitHub Releases.** For a full release, the new tag is the latest release
   (a pre-release, with a hyphen, is never marked the latest: `release.yml` lines 93-103). Each plugin
   and skill release is published and verified as step 4 does. Leave every older binary, plugin and skill file untouched; a
   published version is frozen.
8. **The install-page mirror follows; it does not gate the release.** Per Steven Mih's 2026-11-29
   ruling (action-state-ops 743e24e7), the actionstate.ai install page follows the latest release
   through a refresh change in the site's own repository, with checksums from each release's
   `SHA256SUMS`; that repository implements and owns it, not this one. Nothing in `release.yml` or
   the scripts here reads or writes the page.
   If the mirror and GitHub Releases ever differ, GitHub Releases is right: report the difference in
   the site's repository.

**Acceptance is a fresh install on a clean machine,** running a real deal check end to end against
the new triple. It is a release reviewer's own run, not a fixture. If a previous release left profiles
in an older layout, confirm such a profile does not block the install. Also render the reports that
fresh installs actually produce (not a fixture) on more than one base system, and check:
- the title and every row;
- no console error;
- a tampered copy reads as failing verification.

## When it goes wrong

- **Release CI failed after the tag was pushed, or a run was rejected.** Fix it on `main` and cut
  the next version (the next rc, or the next patch for a full release). A pushed tag cannot be
  moved or deleted.
- **A release workflow was re-run.** A published release cannot change, so a re-run of any
  release fails at the publish step; only a draft left by a run that died mid-upload is finished.
  Cut the next version instead.

## Repository settings

The approval rule, the tag protection and immutable releases are repository settings. A repository admin applies them
with [`scripts/release-settings.sh`](../scripts/release-settings.sh): run it with no argument to
print what it would set, `--apply` to set it, and `--show` to print what GitHub holds. It sets:

- **Two deployment environments,** each with both release reviewers as required reviewers and no
  admin bypass:
  - `release`, accepting only tags matching `v*`;
  - `release-candidate`, accepting only tags matching `v*-*`, so a full release cannot run in it.

  Both have prevent self-review off, so whoever pushed the tag may approve the run.
- **Two tag rulesets on `refs/tags/v*`,** both active:
  - "release tags: maintainers create": only the maintain and admin roles may create a release tag;
  - "release tags: immutable": nobody may update, force-move or delete a release tag. It has no
    bypass actors, so admins are bound too.
- **Immutable releases:** once a release is published, nobody can replace or remove its assets.
  Installs rely on this: they check each file against the `SHA256SUMS` of the release they fetch
  from GitHub Releases (RELEASE-TRANSPARENCY.md, section 3). It covers releases published after it is turned on.

Each release reviewer watches the repository for releases (Watch, Custom, Releases), so GitHub
tells them about every release published; that is how a release nobody meant gets noticed.

Every Action in `release.yml` is pinned by full commit SHA; keep it so when you bump one.
