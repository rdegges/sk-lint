# sk-lint

Static analysis and live harness verification for agent skills. Lints `SKILL.md`
files for structure and spec compliance, then installs and verifies them across
supported coding agent harnesses.

## Build and run

From the repo root:

```
go build -o sk-lint .
```

## Lint

```
./sk-lint lint path/to/skill            # one skill folder
./sk-lint lint path/to/skill/SKILL.md   # the same skill, by file
./sk-lint lint .                        # every skill in a repository
```

`lint` is Layer 1: fast, static, and happy to run with no other tools
installed. A finding has a location, a severity, a rule ID, and a hint:

```
/repo/skills/pdf-tools/SKILL.md:5:12: error SK110: field "metadata.version": must be a string (got float)
    hint: quote `1.0` so that YAML reads it as a string: `version: "1.0"`
```

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | No errors. There may be warnings. |
| 1 | At least one error. A path that does not exist and a folder without skills are errors. |
| 2 | Bad usage, such as an unknown flag or format. |

### Rules

Errors break the [Agent Skills spec](https://agentskills.io/specification), so
a harness can reject the skill. Warnings are advice. The rules are
the portable baseline that every harness shares. No harness-specific rule runs
by default.

| ID | Name | Severity | What it checks |
| --- | --- | --- | --- |
| `SK001` | `unreadable-path` | error | The path does not exist, cannot be read, or is not a skill |
| `SK002` | `missing-skill-file` | error | No SKILL.md was found, or its name has the wrong case |
| `SK003` | `unreadable-skill-file` | error | SKILL.md is a broken link, is not a regular file, or cannot be read |
| `SK004` | `skill-file-too-large` | error | SKILL.md is larger than 1 MiB |
| `SK101` | `missing-frontmatter` | error | The YAML frontmatter is missing or not closed |
| `SK102` | `invalid-frontmatter` | error | The frontmatter is not one valid YAML mapping with string keys |
| `SK103` | `duplicate-field` | error | A frontmatter key appears more than once |
| `SK104` | `unknown-field` | error | A frontmatter key is not in the Agent Skills spec |
| `SK105` | `empty-field` | error | `name` or `description` is missing, or a field is blank |
| `SK106` | `field-type` | error | A field that must be a string has another YAML type |
| `SK107` | `name-format` | error | `name` is not 1-64 lowercase letters, digits, and single hyphens |
| `SK108` | `name-directory-mismatch` | error | `name` does not match the skill's directory name |
| `SK109` | `field-length` | error | `description` or `compatibility` is too long |
| `SK110` | `metadata-value` | error | `metadata` is not a map of strings to strings |
| `SK111` | `vague-name` | warning | `name` is a generic word such as `helper` or `utils` |
| `SK112` | `terse-description` | warning | `description` is too short to say what the skill does and when to use it |
| `SK201` | `broken-link` | warning | A relative Markdown link points at a file that does not exist |
| `SK202` | `missing-file-reference` | warning | The body mentions a `scripts/`, `references/`, or `assets/` file that does not exist |
| `SK203` | `body-too-long` | warning | The body is longer than 500 lines |
| `SK301` | `duplicate-skill-name` | warning | Two skills found in one scan have the same name |

IDs are stable. A rule keeps its ID, and an ID is never reused.

`SK201` skips URLs, anchors, absolute paths, and links inside code. `SK202`
reads code too, because that is where most skills name their scripts. Both skip
placeholders such as `scripts/<name>.py`. A path that is both a broken link and
a mention is reported once, as `SK201`.

### Scanning a repository

`lint` searches the folder you give it and every folder below it for `SKILL.md`,
with these limits:

- In `.claude`, `.agents`, `.cursor`, `.github`, `.codex`, `.grok`, `.opencode`,
  and `.pi`, it only searches `skills/`. It skips other hidden folders.
- It skips `node_modules` and `vendor`.
- It skips `scripts/`, `references/`, and `assets/` inside a skill, where a
  `SKILL.md` is a template or an example.
- It follows a folder symlink that leads to a skill, and one that stands in for
  `skills/` in the folders above. A skill that several links lead to is linted
  once.

Two different skills with the same name get a `SK301` warning.

### Output formats

```
./sk-lint lint . --format text     # the default
./sk-lint lint . --format json
./sk-lint lint . --format github
./sk-lint lint . --format sarif > sk-lint.sarif
```

- `text` prints findings to stderr when there are errors, and to stdout when
  there are only warnings. The other formats always use stdout.
- `json` is one object with `schema_version`, `path`, `skills`, `errors`,
  `warnings`, and `findings`. A finding has `rule_id`, `severity`, `file`,
  `line`, `column`, `field`, `message`, `hint`, and `spec_url`. `line` and
  `column` start at 1, and are `null` when the finding is about a whole file or
  folder.
- `github` prints
  [workflow commands](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-commands),
  which GitHub Actions shows as annotations on a pull request.
- `sarif` is SARIF 2.1.0, for GitHub code scanning and other viewers.

Except in `text`, file paths are relative to `GITHUB_WORKSPACE` or the working
directory when the file is inside one of them.

## Run with pre-commit

To lint skills on every commit with [pre-commit](https://pre-commit.com), add
this to `.pre-commit-config.yaml`:

```yaml
repos:
  - repo: https://github.com/rdegges/sk-lint
    rev: <tag or commit SHA>
    hooks:
      - id: sk-lint
```

The hook runs when a commit adds or changes a `SKILL.md` or any file under a
`skills/` folder. It then lints every skill in the repository. To lint only one
folder, set `args: [path/to/skills]`.

Errors block the commit. Warnings do not, and pre-commit hides the output of a
hook that passes. Set `verbose: true` on the hook to see them.

pre-commit builds the hook with the `go` on your `PATH`, which must be 1.26 or
newer. If you have no Go, pre-commit downloads it. If yours is older, set
`language_version` on the hook to a full Go version, such as `1.26.0`.

## Verify with a live harness

`verify` is Layer 2. It runs the static lint first, then asks a real harness
CLI to load the skill. It is opt-in. Plain `sk-lint lint` never shells out.

```
./sk-lint verify --harness claude path/to/skill
./sk-lint verify --harness=claude path/to/skill
```

`verify` takes one skill, as a folder or a `SKILL.md`. It does not scan a
repository.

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

Lint errors also exit 1, and bad usage exits 2. Lint warnings do not fail the run. `--harness all` skips harnesses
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
go run . lint .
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

## GitHub Action

The action installs `sk-lint` and runs it. It works on Linux, macOS, and
Windows runners. By default it lints every skill in the repository and shows
the findings as annotations:

```yaml
permissions:
  contents: read

jobs:
  skills:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: rdegges/sk-lint@main
        with:
          version: local
```

There is no published release yet, so set `version: local` for now. Without a
release, the default, `latest`, stops with an error. For runs you can repeat,
replace `main` with a commit SHA.

| Input | Default | Meaning |
| --- | --- | --- |
| `mode` | `lint` | `lint` or `verify` |
| `path` | `.` | The path to check. `verify` takes one skill. |
| `format` | `github` | `text`, `json`, `github`, or `sarif`. `verify` only prints `text`. |
| `output-file` | | Also write the report to this file |
| `harness` | | `verify` only, and required there: harness names, or `all` |
| `require` | | `verify` only: harnesses that must report `loaded`, or `all` |
| `live` | `false` | `verify` only: `true` also starts a live session |
| `version` | `latest` | `latest`, a release tag such as `v0.1.0`, or `local` |

The step fails when `sk-lint` exits non-zero. `latest` and a tag download a
release archive and check its SHA-256 against the release's `checksums.txt`.
`local` builds the source of the action itself, at the ref in `uses:`. It
installs the Go version from `go.mod`, which stays on `PATH` for later steps.

To send findings to code scanning, write a SARIF file and upload it even when
the lint step fails. The job needs `security-events: write`:

```yaml
      - uses: rdegges/sk-lint@main
        with:
          version: local
          format: sarif
          output-file: sk-lint.sarif
      - uses: github/codeql-action/upload-sarif@v4
        if: success() || failure()
        with:
          sarif_file: sk-lint.sarif
```

`verify` does not install harness CLIs. Install them in an earlier step:

```yaml
      - run: npm install -g @openai/codex
      - uses: rdegges/sk-lint@main
        with:
          version: local
          mode: verify
          path: skills/my-skill
          harness: codex
          require: codex
```

## Releases

Pushing a tag such as `v0.1.0` runs the release workflow. It runs the full CI
workflow first and publishes nothing if a check fails. GoReleaser then builds
static binaries for Linux (`amd64` and `arm64`), macOS (`amd64` and `arm64`),
Windows (`amd64`), and FreeBSD (`amd64` and `arm64`). The GitHub Release gets
those binaries in archives (`tar.gz` on Unix, `zip` on Windows), a SHA256
`checksums.txt`, and Linux `.deb` and `.rpm` packages.

You can also run the Release workflow by hand from the Actions tab. A manual
run builds a snapshot and stops there.

A version tag also pushes a Homebrew formula for macOS and Linux to
[`rdegges/homebrew-tap`](https://github.com/rdegges/homebrew-tap). That needs a
`HOMEBREW_TAP_GITHUB_TOKEN` repository secret with contents write on the tap.
The release job stops before it publishes anything if the secret is missing.

Scoop and Winget are described in `.goreleaser.yaml` and left turned off. Each
one needs its own repo (a Scoop bucket and a Winget package fork) and a token
that can write to it.

## License

MIT. See the `LICENSE` file.
