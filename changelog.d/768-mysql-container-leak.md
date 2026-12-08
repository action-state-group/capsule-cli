- `scripts/test.sh` no longer leaves its MySQL container or the container's
  anonymous volume behind when a run is cancelled while Docker is still
  creating it (#768).
