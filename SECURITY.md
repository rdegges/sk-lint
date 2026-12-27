# Security

## Report a vulnerability

Do not open a public issue. Use
[private vulnerability reporting](https://github.com/rdegges/sk-lint/security/advisories/new)
on GitHub, which only the maintainers can read.

Include the `sk-lint --version` output, a skill or command that shows the
problem, and what an attacker gains from it.

## Supported versions

The newest release gets security fixes. Before the first release, that is the
`main` branch.

## Running verify safely

`sk-lint lint` only reads files. It starts no other program and uses no network,
so it is the right choice for skills you do not trust.

`sk-lint verify` starts real harness CLIs, such as Claude Code or Codex, and
gives them the skill. Treat that like running code from the skill's author:

- **A harness can execute code.** `sk-lint` does not run the skill's scripts,
  but it cannot control what a harness does with a skill it loads.
- **A harness can read your environment.** `verify` points `HOME` and the
  harness settings at a temporary folder. That protects your settings. It is not
  a sandbox. The process runs as you, so it can read your files.
- **Most environment variables pass through.** Without `--live`, `verify`
  removes the known API keys of the harness it starts. Others, such as
  `GITHUB_TOKEN` or cloud credentials, stay.
- **`--live` puts the skill in front of a model** and gives the harness its
  credentials. A hostile skill can carry a prompt injection, and the session can
  cost money.

For skills you do not trust, and for pull requests from forks:

- Use `lint`. It is enough to block a broken skill.
- If you need `verify`, run it in a container or a virtual machine that you
  throw away, with no secrets in it.
- In GitHub Actions, use the `pull_request` event with
  `permissions: contents: read`. Never check out a fork's code in a
  `pull_request_target` workflow and run `verify` on it.
- Leave `--live` off.

## The GitHub Action

The action checks each download against the release's `checksums.txt`. That
catches a damaged or swapped archive. It does not protect you if the release
itself is compromised, because both files come from the same place. To control
exactly what runs, pin the action to a full commit SHA and set `version` to a
release tag, or use `version: local` to build from the pinned source.
