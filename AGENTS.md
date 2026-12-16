# Contributor guidance

This repository contains capsulectl, a CLI wrapper over emit, artifact storage, and CLL.

- Keep reusable storage in capsule-evidence/go/artifact, not in this CLI repository.
- Before adding a new component, page, pack, format or pin, name the existing one it extends. If none fits, say why in the PR; a new kind of thing needs the product owner's approval.
- Reuse emit and CLL libraries; do not reimplement AAC digest/signature rules.
- Preserve exact bytes and explicit digest bindings; unbound attachments are not
  authenticated Capsule content. Trusted keys come from deployment policy.
- Use parameterized SQL, check iteration/close errors, and preserve transaction
  ownership. Never access production databases from tests.
- Use testify assert/require in tests. Keep application-specific one-off migration
  tools and fixtures outside this repository.
- Do not edit `CHANGELOG.md` in a pull request: add a fragment `changelog.d/<short-name>.md`
  holding the entry for `## Unreleased` (see `changelog.d/README.md`), so parallel pull
  requests never conflict there.
- Before every push: `make check-light` (needs python3, and Docker and Chrome when it
  runs tests). It runs the `quality` and changelog checks, the repository walk test, and
  plain and race tests of the Go packages holding a changed file (`scripts/light-packages.sh`).
  The full suite is CI's: pull requests run every case without the race detector (`test`)
  and `report page renders and checks itself`; the eight race shards run on pushes to main,
  the nightly and manual runs, and a red main or nightly run opens a `ci-red` issue. A pull
  request job that is skipped or missing on the final head is run locally (`make check`)
  before merge; `seal-pr-capsule` tests nothing and has no local run.
- Before an authorized commit, format, tidy modules, run tests and vet. Use DCO
  sign-off and conventional commit messages. Never commit secrets or local plans.
