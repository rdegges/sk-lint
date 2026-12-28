# Security

## Report a vulnerability

Do not put the details in a public issue. Use GitHub's
[private report form](https://github.com/rdegges/sk-lint/security/advisories/new).
If the form is not available, open an issue that asks for a private contact and
says nothing else about the problem.

Include the `sk-lint --version` output, what an attacker can do, and the
smallest skill that shows it.

Fixes go into the latest release. Until the first release, they go into `main`.

## Check skills you do not trust

A skill is instructions for an agent, and it can carry scripts. Treat a skill
from a stranger's pull request as untrusted code.

| Command | What it does with the skill | Untrusted skill |
| --- | --- | --- |
| `sk-lint lint` | Reads files. It starts no other program and makes no network request. | Safe to run |
| `sk-lint verify` | Gives a copy of the skill to a real harness CLI. It starts no model session. | Only in a throwaway environment without secrets |
| `sk-lint verify --live` | Also starts a model session that has your credentials and can see the skill. | Do not run |

### What `verify` does not protect

`verify` uses a temporary home folder so that it does not touch your harness
config. That is not a sandbox:

- The harness runs as your user. It can read your files and use the network.
- The harness inherits your environment. Without `--live`, `sk-lint` removes the
  main API keys for that harness, but it passes on everything else, such as
  `GITHUB_TOKEN` or a cloud credential.
- A symlink to a file is followed, so the copy can hold a file from outside the
  skill. Symlinks to folders are not copied.

### Why `--live` is different

- The model reads the skill's name and description, which can hold instructions
  for it (prompt injection). The model may follow them.
- The session has a real credential, and it can cost money.
- Tool limits depend on the harness. For example, the OpenCode session approves
  tool use automatically.
- The result comes from the model's reply. A hostile skill can influence it, so
  it does not show that the skill is safe.

### In GitHub Actions

- Lint pull requests with the `pull_request` event and `contents: read`. A pull
  request from a fork then gets no repository secrets.
- Do not use `pull_request_target` to check out and test a pull request's code.
  That event can give the job secrets and a token that can write.
- If you run `verify` on pull requests, use a GitHub-hosted runner, pass no
  secrets, and set `persist-credentials: false` on `actions/checkout`.
- Run `--live` only on skills that someone has read, for example after a merge
  or behind an [environment](https://docs.github.com/en/actions/concepts/workflows-and-actions/deployment-environments)
  with required reviewers. Use a separate API key with a low spending limit.

`sk-lint` checks format and loading. It does not look for malicious content, so
a skill that passes can still be harmful.
