### Changed (dependencies): capsule-cli moves to the capsule-evidence module and names

capsule-cli now imports `github.com/action-state-group/capsule-evidence/go` (v0.8.0) instead of `capsule-emit/go`. The Python agreement tests run against `capsule-evidence` 0.23.0 and agent-action-capsule 0.22.0, and the docs, help and error text and comments name capsule-evidence. No command or flag changes. ([#859](https://github.com/action-state-group/capsule-cli/issues/859))
