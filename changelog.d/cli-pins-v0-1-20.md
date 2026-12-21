### Changed (deps): require capsule-evidence capsulectl v0.1.21, capsule-evidence go v0.10.0 and capsule-viewer go v0.43.0

Every plugin in this release reports core v0.1.21 as its `core_version`: install them beside capsulectl v0.1.21. With capsulectl v0.1.21 a failed command prints one `capsule-cli-result/v1` object; for a plugin that ran, the core writes it only when stdout is a pipe or a file and the plugin failed without writing a byte. `docs/PLUGINS.md` and the capsulectl skill reference say so.
