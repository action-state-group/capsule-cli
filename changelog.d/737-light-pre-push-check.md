- **Changed:** the check before a push is `make check-light`: the quality checks and both
  test passes of the Go packages the change reaches. `make check` still runs the full set
  locally (#737).
