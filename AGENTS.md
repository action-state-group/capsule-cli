# Contributor guidance

This repository will contain a CLI wrapper over emit, artifact storage, and CLL.

- Keep reusable storage in capsule-emit/go/artifact, not in this CLI repository.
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
- Before every push: `make check` (under 10 min on an Apple-silicon Mac; needs Docker,
  Chrome and python3). It runs every pull request job but `seal-pr-capsule`, and the race
  pass, so a push never waits on GitHub CI. Pull requests run only the fast set; the eight
  race shards run on pushes to main, the nightly and manual runs.
- Before an authorized commit, format, tidy modules, run tests and vet. Use DCO
  sign-off and conventional commit messages. Never commit secrets or local plans.
