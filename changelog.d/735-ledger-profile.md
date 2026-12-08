### Added

- A read-only `ledger` profile (`--type ledger --ledger DIR|URL`) over the Go
  artifact store and CLL backends: SQLite directory ledgers, and MySQL and
  PostgreSQL ledgers with select-only credentials. `verify` grades each record
  by its class, so an unsigned entry is never reported as tampering; `get` and
  `cll list` read it, and every write is refused (#735).
