# Contributing to capsule-cli

Commits are signed off (`git commit -s`, the Developer Certificate of Origin).
CI checks formatting, module files, vet and the build, and runs every case
without the race detector. The suite under the race detector runs on pushes
to `main`, the nightly and manual runs, not on pull requests. Before every
push run `make check-light`: the quality checks, and both test passes of the
Go packages holding a file you changed; packages that only import what changed
are left to CI. `make check` runs every pull request job but the capsule seal,
and both test passes of every package. See "Tests" and "Continuous
integration" in the README.

## Changelog

Do not edit `CHANGELOG.md` in a pull request. Add a fragment `changelog.d/<short-name>.md`
holding the entry for `## Unreleased` (a `- **Changed:** ...` bullet, as the changelog writes
them). CI checks its format; the release folds it in. See `changelog.d/README.md`.

## Running the tests the way CI does

```bash
make test    # MySQL; every case under the race detector, then every case without it
```

`make test` needs Docker, Chrome or Chromium, and python3 with `venv`; it installs the pinned
Python verifiers into `~/.cache/capsule-cli` on the first run (README, Continuous integration).

If you call `go test -race` yourself, pass `-timeout=15m` as the script does.
Without it, `go test` stops a package after 10 minutes and reports a failure.

## Race failures

A -race failure that does not reproduce is not resolved, it is recorded. A PR
can't clear review on "two reruns passed": it must name the failing test, link
a reproduction, link the hunt that recorded it, or argue the failure mode
can't occur in the changed code.

Capture the full output, not the summary: a race report is printed above the
`FAIL` line, and a report from a goroutine that outlived its test names no
test. `GORACE='halt_on_error=1 log_path=/tmp/race'` keeps the first report
intact.
