- **Fixed:** building two command trees at once (`NewCommandWith`) no longer races on the
  registered grafts, which failed a plugin's `go test -race` since v0.1.12. A graft's build callback
  must be safe to call at once. A plugin's `--help` lists the same added commands as before. (#829)
