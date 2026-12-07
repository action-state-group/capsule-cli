- **Changed:** the check before a push is `make check-light`: the quality checks and both
  test passes of the Go packages holding a changed file; packages that only import what
  changed are left to CI. `make check` still runs every pull request job but the capsule
  seal, and both test passes, locally (#737).
