### Fixed: a failed command's spoken line says what failed, and an untrusted signer is named

- The spoken error lines no longer say "I've stopped" for a command that is not the whole run: they say that step did not finish (or was not run, or could not be recorded) and state only what that case establishes about payment and recording.
- A record signed by a key the profile does not list is now spoken as "signed by someone who isn't on my trusted list" instead of "Something went wrong on this device". The `error` line, exit codes and JSON members are unchanged.
