### Fixed

- `record action` and `record answer` refuse a profile with no operator before any check plugin runs, any command starts or any approval is read, naming `--operator` and the profile's operator, instead of failing at sealing with a message about `--request` ([#835](https://github.com/action-state-group/capsule-cli/issues/835)).
- An unknown command of an installed plugin (one built with this release's `cli` package) says the command is unknown and lists the plugin's commands, instead of telling the user to install the plugin ([#824](https://github.com/action-state-group/capsule-cli/issues/824)).
