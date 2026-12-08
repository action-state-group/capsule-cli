- The refusal of a store that is not initialized, a mistyped log id included, now says
  "Record keeping is not set up on this device yet." in `say` instead of "Something went
  wrong on this device."; `error` is unchanged. The built-in wording pack gains the key
  `say.error.cause.not_set_up`: a pinned wording pack without it is not used (the built-in
  pack speaks) until it holds the key and is pinned again.
