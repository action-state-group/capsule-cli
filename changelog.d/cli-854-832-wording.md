### Fixed: a failed command's spoken line says what failed, and an untrusted signer is named

- The spoken error lines no longer say "I've stopped" for a command that is not the whole run: they say that command did not finish (or did not go ahead, or could not be recorded) and state only what that case establishes about payment and recording.
- A record signed by a key the profile does not list is now spoken as "signed by someone the profile doesn't trust" instead of "Something went wrong on this device". The `error` line, exit codes and JSON members are unchanged.
