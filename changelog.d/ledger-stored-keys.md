### Fixed: a `ledger` profile no longer reports an unlisted ML-DSA signer as a changed record

- A `ledger` profile resolves an ML-DSA record's signature with the public key the ledger stored beside it. A record signed by a key the profile does not list is graded could not check (exit 3), not `failed`, and `get` refuses it as an untrusted producer.
- A `ledger` profile with no trusted key now reads ML-DSA records.
- Known limitation: a record whose stored key was purged, from a signer the profile does not list, is still `failed`, although that does not show it changed (capsule-evidence#881).
- The untrusted-producer message names `trusted_cose_keys` as well as `trusted_keys` (capsule-cli#809).
