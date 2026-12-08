- Tests: the check plugin failure test uses a 1s plugin timeout only for its `timeout` case
  and 60s for the others, so a loaded host is less likely to report another failure as a timeout.
