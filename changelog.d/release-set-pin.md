- CI checks the shared components' Go modules against the release set `release-set.pin` names: a module behind or off the
  set fails, a newer released or merged one passes (`scripts/check-release-set.sh`).
