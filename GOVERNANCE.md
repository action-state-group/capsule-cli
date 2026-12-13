<!-- SPDX-License-Identifier: Apache-2.0 -->
# Governance

This repository carries `capsulectl`, a command-line tool that seals agent
actions as capsules in the format of
[agent-action-capsule](https://github.com/action-state-group/agent-action-capsule),
appends them to a
[Checkpointed Local Log](https://github.com/action-state-group/checkpointed-local-log),
and checks both again. The formats are specified as individual IETF
Internet-Drafts; this repository implements them and does not define them.
This file states how the repository is run.

## Roles

- **Contributors**: anyone who opens an issue or a pull request. Contributions
  are made under the Developer Certificate of Origin (`git commit -s`); there
  is no CLA.
- **Maintainers**: review and merge changes, run releases, and look after the
  repository. Contributors from any organization can become maintainers
  through sustained, good-quality contribution and review; existing
  maintainers extend the invitation. Maintainership is not tied to an
  employer.

## How changes are made

Changes are made by pull request, in public.

- A maintainer merges a pull request once its CI checks pass. A significant
  change (a new command, a changed output or exit code, a changed plugin
  interface) gets an issue first.
- A change to how a capsule, a log entry or a checkpoint is built or checked
  follows the specification. Where the code and the specification disagree,
  the specification is fixed first, in its own repository, and this repository
  follows it.
- A release is a reviewed pull request; see [docs/RELEASING.md](docs/RELEASING.md).
- Where maintainers disagree, the discussion is resolved in the issue or pull
  request, and the reasoning is recorded there.

## Plugins

The core builds and runs without any plugin. Plugins build and release from
their own repositories under their own governance
([docs/PLUGINS.md](docs/PLUGINS.md)); this repository is not responsible for
their behaviour.

## The specifications

Repository merges do not submit anything to the IETF. Each specification's
standing, including any Working Group adoption, is decided through the IETF
process, not by this repository.

## Code of Conduct

Everyone taking part follows the
[agent-action-capsule Code of Conduct](https://github.com/action-state-group/agent-action-capsule/blob/main/CODE_OF_CONDUCT.md).

## Licensing

The code is Apache-2.0; see [LICENSE](LICENSE).
