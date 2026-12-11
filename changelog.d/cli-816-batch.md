- A `ledger` profile that pins any key now holds disclosure lines to its pins. On
  a profile with only Ed25519 `trusted_keys`, a disclosure line signed by a key it
  does not list reads as not checked, so a ledger that verified clean before can
  now report it; add the signer's key to the profile if you trust it. A profile
  with no pinned keys behaves as before. (#816)
- `commitment publish` refuses a `--subject` list with neither `checkpoints` nor
  `full_history`, since its stapled history card can only be asked over those.
  `commitment find`'s live check asks one the commitment lists, and says
  `NOT_CHECKED` when it lists neither. The skill's ask guide takes the subject and
  the derivation from the commitment instead of assuming `history_card/1`. (#818)
- `plugin install` that put the new plugin in place but could not sync its
  directory now says `installed, durability not confirmed` and exits 3, not 1, so
  a script can tell it from an install that did not happen. (#729)
- A plugin's own `--help` is headed by the plugin and lists only its commands. Core
  commands still run there; the help says so and names what the plugin adds to
  them. (#722)
- A countersigner directory that lists one key under two names resolves it to
  neither (`unresolved_signer`), and a key id matches only as 64 lowercase hex
  characters, as AAC reads it. (#653)
- `countersign request`'s refusal of a bundle with disclosures now asks for a
  bundle with no `disclosures` member. (#652)
- `cll verify` verifies a checkpoint of a book profile's window log by asking the
  profile's plugin, instead of reporting that stored state conflicts; the conflict
  that remains names the log ids. (#709)
