### Added

- A read-only `ledger` profile (`--type ledger --ledger DIR|URL`) over the Go
  artifact store and CLL backends: SQLite directory ledgers, and MySQL and
  PostgreSQL ledgers with select-only credentials. `verify` grades each record
  by its class, and does not report an entry as
  tampering merely because it is unsigned; `get` and `cll list` read it, and
  every write is refused. Only a signed capsule counts as verified evidence
  (#735).
