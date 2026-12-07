.PHONY: build install test check check-light

# capsulectl. The first-party plugins build in their own repositories
# (capsule-cli#326, docs/PLUGINS.md), except the presentation plugin, the page
# renderer (capsule-cli#719): `bundle --html` and `presentation` need it, so
# `make install` installs it too (go install), and `capsulectl plugin install` places a built copy.
build:
	go build -o capsulectl ./cmd/capsulectl

install:
	go install ./cmd/capsulectl
	go install ./cmd/capsulectl-presentation

test:
	bash scripts/test.sh

# Every pull request job but seal-pr-capsule, both test passes included
# (scripts/check.sh).
check:
	bash scripts/check.sh

# Before every push: the quality checks and the tests the change touches
# (scripts/check.sh --light).
check-light:
	bash scripts/check.sh --light
