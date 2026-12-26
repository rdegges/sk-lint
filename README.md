# sk-lint

Static analysis and live harness verification for agent skills. Lints `SKILL.md`
files for structure and spec compliance, then installs and verifies them across
supported coding agent harnesses.

## Build and run

From the repo root:

```
go build -o sk-lint .
```

Lint one skill folder:

```
./sk-lint lint path/to/skill
```

`lint` reads `SKILL.md` in that folder. It checks the YAML frontmatter for
`name` and `description`, checks `name` against the Agent Skills rules
(lowercase letters, digits, hyphens, 1-64 characters, no leading, trailing,
or consecutive hyphens), and checks that the folder name matches `name`.
A clean skill exits 0. Problems, a missing path, and bad usage exit non-zero.

`lint` is Layer 1: fast, static, and happy to run with no other tools
installed.

## Verify with a live harness

`verify` is Layer 2. It runs the static lint first, then asks a real harness
CLI to load the skill. It is opt-in. Plain `sk-lint lint` never shells out.

```
./sk-lint verify --harness claude path/to/skill
./sk-lint verify --harness=claude path/to/skill
```

`--harness` can be repeated or comma-separated. `--harness all` runs every
harness this build knows about. Today that list is `claude`, `codex`, `cursor`, `opencode`, and `pi`.

A run prints the lint result and one status line per harness, including the
harness CLI version when it reports one:

| Status | Meaning | Exits non-zero |
| --- | --- | --- |
| `loaded` | The harness reported the skill. | No |
| `failed` | The harness did not accept the skill, or a check broke. | Yes |
| `not verified` | The harness ran, but cannot say whether the skill loaded. | Only with `--require` |
| `not installed` | The harness CLI was not found. | If you named the harness, or with `--require` |

Lint problems and bad usage also exit non-zero. `--harness all` skips harnesses
that are not installed, so it can exit 0 without loading the skill anywhere.

In CI, use `--require` to say which harnesses have to report `loaded`. It takes
the same names as `--harness`. `--require all` means every harness in the run.

```
./sk-lint verify --harness all --require claude,codex path/to/skill
./sk-lint verify --harness claude,codex --require all path/to/skill
```

Directory symlinks inside a skill are not copied into the temporary workspace.
`verify` prints a `note:` line for each one it leaves out.

### Claude Code (`claude`)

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
./sk-lint verify --harness claude --live path/to/skill
```

### Cursor / Grok Build (`cursor`)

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
./sk-lint verify --harness cursor path/to/skill
./sk-lint verify --harness cursor --live path/to/skill
```

### OpenAI Codex (`codex`)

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
./sk-lint verify --harness codex path/to/skill
./sk-lint verify --harness codex --live path/to/skill
```

### OpenCode (`opencode`)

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
./sk-lint verify --harness opencode path/to/skill
./sk-lint verify --harness opencode --live path/to/skill
```

### Pi (`pi`)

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
./sk-lint verify --harness pi path/to/skill
./sk-lint verify --harness pi --live path/to/skill
./sk-lint verify --harness all path/to/skill
```

You can also run it without building a binary:

```
go run . lint path/to/skill
go run . verify --harness claude path/to/skill
go run . verify --harness codex path/to/skill
go run . verify --harness cursor path/to/skill
go run . verify --harness opencode path/to/skill
go run . verify --harness pi path/to/skill
```

Print the build version:

```
./sk-lint --version
```

A binary you build yourself prints `dev`. Release binaries print the tag,
commit, and date baked in at build time.

## Releases

Pushing a tag such as `v0.1.0` runs the release workflow. It runs the full CI
workflow first and publishes nothing if a check fails. GoReleaser then builds
static binaries for Linux (`amd64` and `arm64`), macOS (`amd64` and `arm64`),
Windows (`amd64`), and FreeBSD (`amd64` and `arm64`). The GitHub Release gets
those binaries in archives (`tar.gz` on Unix, `zip` on Windows), a SHA256
`checksums.txt`, and Linux `.deb` and `.rpm` packages.

You can also run the Release workflow by hand from the Actions tab. A manual
run builds a snapshot and stops there.

Homebrew, Scoop, and Winget are described in `.goreleaser.yaml` and left
turned off. Each one needs its own repo (a Homebrew tap, a Scoop bucket, and
a Winget package fork) and a token that can write to it. A version tag
publishes the GitHub Release and the Linux packages without those.

## License

MIT. See the `LICENSE` file.
