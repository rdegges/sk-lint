# sk-lint

**Other linters check your skill's syntax. sk-lint proves it loads.**

[Agent skills](https://agentskills.io) are folders with a `SKILL.md` file that
coding agents read. A skill can look fine and still never load. `sk-lint lint`
checks skills against the spec. `sk-lint verify` then asks the real CLI of
Claude Code, Codex, Cursor / Grok Build, OpenCode, or Pi whether the skill
loaded.

This skill follows the spec, so lint passes. Claude Code loads it, but Codex
does not:

```
$ sk-lint lint .
/repo: ok (1 skill)

$ sk-lint verify --harness claude,codex skills/pdf-tools
/repo/skills/pdf-tools: ok
claude 2.1.352: loaded
codex 0.180.0: failed
/repo/skills/pdf-tools/SKILL.md: missing YAML frontmatter delimited by ---
```

The file starts with a byte order mark, an invisible character that some
editors add. Without it, both harnesses report `loaded`.

## Install

With Go 1.26 or newer:

```
go install github.com/rdegges/sk-lint@latest
```

`go install`, the GitHub Action, and pre-commit work today. There is no release yet:

| Method | How to use it | Available |
| --- | --- | --- |
| Homebrew | `brew install rdegges/tap/sk-lint` | After the first release |
| Binary | Download an archive for Linux, macOS, Windows, or FreeBSD from [Releases](https://github.com/rdegges/sk-lint/releases) | After the first release |
| Debian, Ubuntu | Download the `.deb`, then `sudo apt install ./sk-lint_<version>_linux_<arch>.deb` | After the first release |
| Fedora, RHEL | Download the `.rpm`, then `sudo dnf install ./sk-lint_<version>_linux_<arch>.rpm` | After the first release |
| GitHub Action | `uses: rdegges/sk-lint@<ref>` in a workflow step | Now, with `version: local` until the first release |
| [pre-commit](https://pre-commit.com) | Add this repository and the hook ID `sk-lint` to `.pre-commit-config.yaml` | Now. Use a commit SHA for `rev` until the first release |

## Quickstart

Lint every skill in a repository. This needs no other tools:

```
sk-lint lint .
```

Then check that one skill loads in every harness you have installed. This needs
no login or API key, and makes no model call:

```
sk-lint verify --harness all path/to/skill
```

Both commands exit 0 on success and 1 when something is wrong. `--harness all`
skips harnesses that are not installed, so in CI, name the ones you need with
[`--require`](#verify-with-a-live-harness).

## Lint

```
sk-lint lint path/to/skill            # one skill folder
sk-lint lint path/to/skill/SKILL.md   # the same skill, by file
sk-lint lint .                        # every skill in a repository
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
sk-lint lint . --format text     # the default
sk-lint lint . --format json
sk-lint lint . --format github
sk-lint lint . --format sarif > sk-lint.sarif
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
sk-lint verify --harness claude path/to/skill
sk-lint verify --harness=claude path/to/skill
```

`verify` takes one skill, as a folder or a `SKILL.md`. It does not scan a
repository.

`--harness` can be repeated or comma-separated. `--harness all` runs every
harness this build knows about. The names are in the [table below](#harnesses).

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
sk-lint verify --harness all --require claude,codex path/to/skill
sk-lint verify --harness claude,codex --require all path/to/skill
```

Directory symlinks inside a skill are not copied into the temporary workspace.
`verify` prints a `note:` line for each one it leaves out.

### Harnesses

| Name | Harness | CLI it runs | Variable for another path |
| --- | --- | --- | --- |
| [`claude`](docs/harnesses.md#claude-code-claude) | Claude Code | `claude` | `SK_LINT_CLAUDE` |
| [`codex`](docs/harnesses.md#openai-codex-codex) | OpenAI Codex | `codex` | `SK_LINT_CODEX` |
| [`cursor`](docs/harnesses.md#cursor--grok-build-cursor) | Cursor / Grok Build | `grok` or `cursor-agent` | `SK_LINT_CURSOR` |
| [`opencode`](docs/harnesses.md#opencode-opencode) | OpenCode | `opencode` | `SK_LINT_OPENCODE` |
| [`pi`](docs/harnesses.md#pi-pi) | Pi | `pi` | `SK_LINT_PI` |

`verify` copies the skill into a temporary workspace, points the harness's home
and config folders there, and deletes the workspace afterwards. Your real
harness config is left alone. [docs/harnesses.md](docs/harnesses.md) lists the
exact commands for each harness.

`--live` also starts a short model session and checks that the model can see the
skill. It needs credentials and can cost money, so it is off by default. Do not
use it on a skill you have not read, such as one from an untrusted pull request.
See [SECURITY.md](SECURITY.md).

## Build version

Print the build version:

```
sk-lint --version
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

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) to build, test, and send a change. Report
security problems as [SECURITY.md](SECURITY.md) describes, not in a public issue.

## License

MIT. See the `LICENSE` file.
