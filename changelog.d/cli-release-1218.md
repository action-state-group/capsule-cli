### Changed (deps): require agent-action-capsule go v0.32.0, checkpointed-local-log go v0.10.0, capsule-evidence capsulectl v0.1.20 and capsule-evidence go v0.9.0

This release requires `capsule-evidence/capsulectl` v0.1.20 (the core every plugin's handshake `core_version` reports, so the plugins install beside a capsulectl v0.1.20 core) and `capsule-evidence/go` v0.9.0, with `agent-action-capsule/go` v0.32.0 and `checkpointed-local-log/go` v0.10.0. No code change was needed. ([#883](https://github.com/action-state-group/capsule-cli/pull/883), evidencebook#2102)
