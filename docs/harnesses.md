# Harnesses

What `sk-lint verify` does with each harness, how to install the CLI, and what
`--live` needs. The [README](../README.md#verify-with-a-live-harness) covers the
flags, statuses, and exit codes.

| Harness | `--harness` | CLI | Path override |
| --- | --- | --- | --- |
| [Claude Code](#claude-code-claude) | `claude` | `claude` | `SK_LINT_CLAUDE` |
| [Cursor / Grok Build](#cursor--grok-build-cursor) | `cursor` | `grok` or `cursor-agent` | `SK_LINT_CURSOR` |
| [OpenAI Codex](#openai-codex-codex) | `codex` | `codex` | `SK_LINT_CODEX` |
| [OpenCode](#opencode-opencode) | `opencode` | `opencode` | `SK_LINT_OPENCODE` |
| [Pi](#pi-pi) | `pi` | `pi` | `SK_LINT_PI` |

`verify` runs these CLIs on your machine. Read the
[security notes](../SECURITY.md#running-verify-safely) before you run it on a
skill you do not trust.

## Claude Code (`claude`)

Install [Claude Code](https://code.claude.com/docs/en/setup) so `claude` is on
your `PATH`. If the binary lives somewhere else, set `SK_LINT_CLAUDE` to that
path.

Default Claude Code verification does not need a login, an API key, or a paid
model call. `sk-lint` copies the skill into a temporary workspace, points
`HOME` and `CLAUDE_CONFIG_DIR` at that workspace, and then runs the real
`claude` CLI:

1. `claude --version`
2. `claude plugin validate` on the staged `skills/` directory, with `--strict`
3. `claude plugin validate` on a temporary plugin that contains the skill
4. `claude --plugin-dir <plugin> plugin details sk-lint-verify`, which has to
   list the skill

The temporary workspace is deleted when the run finishes. Your real
`~/.claude` directory is left alone.

`--live` is optional. It starts a short `claude -p` session and checks that
the model can see the skill. That path needs a Claude Code login or
`ANTHROPIC_API_KEY`, and it can incur usage. Leave it off unless you want
that extra check.

```
sk-lint verify --harness claude --live path/to/skill
```

## Cursor / Grok Build (`cursor`)

Install [Grok Build](https://cursor.com/docs/cli/overview) so `grok` is on
your `PATH`, or install the Cursor Agent CLI so `cursor-agent` is on your
`PATH`. If the binary lives somewhere else, set `SK_LINT_CURSOR` to that
path. When both are installed, `sk-lint` prefers `grok` because that CLI can
list discovered skills locally.

Default Cursor / Grok Build verification does not need a login, an API key,
or a paid model call. `sk-lint` copies the skill into a temporary workspace
under `.cursor/skills/`, `.agents/skills/`, and `.grok/skills/`, points
`HOME`, `CURSOR_CONFIG_DIR`, and `GROK_HOME` at that workspace, and then
runs the real CLI:

1. `grok --version` or `cursor-agent --version`
2. If the CLI supports it, `grok --trust inspect --json`, which has to list
   the staged skill. Untrusted inspect omits project skills, so `--trust` is
   required for this local check.
3. The legacy Cursor Agent CLI has no `inspect` command. On that CLI,
   default verify reports `not verified`, because the CLI cannot list loaded
   skills without a session. `--live` can report `loaded` there.

The temporary workspace is deleted when the run finishes. Your real
`~/.cursor` and `~/.grok` directories are left alone.

`--live` is optional. It starts a short print-mode session and checks that
the model can see the skill. That path needs a Cursor / Grok Build login,
`CURSOR_API_KEY`, `GROK_BUILD_API_KEY`, or `XAI_API_KEY`, and it can incur
usage. Leave it off unless you want that extra check.

```
sk-lint verify --harness cursor path/to/skill
sk-lint verify --harness cursor --live path/to/skill
```

## OpenAI Codex (`codex`)

Install [Codex CLI](https://developers.openai.com/codex/cli) so `codex` is on
your `PATH`. If the binary lives somewhere else, set `SK_LINT_CODEX` to that
path.

Default Codex verification does not need a login, an API key, or a paid model
call. `sk-lint` copies the skill into a temporary workspace at
`.agents/skills/<name>`, points `HOME`, `USERPROFILE`, and `CODEX_HOME` at that
workspace, and then runs the real `codex` CLI:

1. `codex --version`
2. Codex app-server `skills/list`, which loads the staged repo skill and reports
   parse errors such as missing frontmatter or a missing `description`
3. `codex debug prompt-input`, which renders the model-visible skill list and
   must include the staged skill

The temporary workspace is deleted when the run finishes. Your real `~/.codex`
directory and `~/.agents/skills` are left alone.

`--live` is optional. It starts a short `codex exec` session and checks that
the model can see the skill. Because the run isolates `CODEX_HOME`, a saved
`~/.codex` login is not reused. `--live` needs `CODEX_API_KEY`,
`OPENAI_API_KEY`, or `CODEX_ACCESS_TOKEN`, and it can incur usage. Leave it
off unless you want that extra check. Default verify drops those keys so it
cannot start a billed session.

```
sk-lint verify --harness codex path/to/skill
sk-lint verify --harness codex --live path/to/skill
```

## OpenCode (`opencode`)

Install [OpenCode](https://opencode.ai/docs/) so `opencode` is on your `PATH`.
If the binary lives somewhere else, set `SK_LINT_OPENCODE` to that path.

Default OpenCode verification does not need a login, an API key, or a paid
model call. `sk-lint` copies the skill into a temporary workspace, points
`HOME`, `USERPROFILE`, `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME`,
and `XDG_CACHE_HOME` at that workspace, and then runs the real `opencode` CLI:

1. `opencode --version`
2. `opencode debug paths`, which has to stay inside the temporary workspace
3. start a private `opencode serve` and poll `GET /api/skill` until discovery
   finishes
4. confirm the staged skill is listed from `.opencode/skills/<name>/SKILL.md`
   and that OpenCode can read that file back

The temporary workspace is deleted when the run finishes. Your real
`~/.config/opencode` directory is left alone.

`--live` is optional. It starts a short `opencode run` session and checks that
the model can see the skill. OpenCode may use a configured provider key or its
built-in free models. That path can incur usage. Leave it off unless you want
that extra check.

```
sk-lint verify --harness opencode path/to/skill
sk-lint verify --harness opencode --live path/to/skill
```

## Pi (`pi`)

Install [Pi](https://github.com/earendil-works/pi) so `pi` is on your `PATH`
(`npm install -g @earendil-works/pi-coding-agent`). Older installs from
`@mariozechner/pi-coding-agent` also work. If the binary lives somewhere else,
set `SK_LINT_PI` to that path.

Default Pi verification does not need a login, an API key, or a paid model
call. `sk-lint` copies the skill into a temporary workspace, points `HOME`,
`USERPROFILE`, and `PI_CODING_AGENT_DIR` at that workspace, and then runs the
real `pi` CLI:

1. `pi --version`
2. Stage the skill where Pi discovers user and project skills:
   `<agent-dir>/skills/<name>/`, `~/.agents/skills/<name>/`,
   `.pi/skills/<name>/`, and `.agents/skills/<name>/`
3. `pi --mode rpc` and `get_commands`, which lists loaded skills without
   starting a model session
4. The same RPC check with `--no-skills --skill <staged skill>`

Pi skips a skill with missing or unreadable frontmatter, or with no
description. Those cases fail verification. The temporary workspace is deleted
when the run finishes. Your real `~/.pi` directory is left alone.

`--live` is optional. It starts a short `pi --print` session and checks that
the model can see the skill. That path needs a provider API key in the
environment, because isolation hides saved Pi logins in your real home
directory, and it can incur usage. Leave it off unless you want that extra
check.

```
sk-lint verify --harness pi path/to/skill
sk-lint verify --harness pi --live path/to/skill
sk-lint verify --harness all path/to/skill
```
