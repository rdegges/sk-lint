# sk-lint

Other linters check your skill's syntax. sk-lint proves it loads.

`sk-lint lint` checks `SKILL.md` files against the
[Agent Skills spec](https://agentskills.io/specification). `sk-lint verify` then
gives the skill to real coding agent CLIs, such as Claude Code and Codex, and
asks each one if the skill loaded.

```
$ sk-lint lint .
skills/pdf-tools/SKILL.md:5:12: error SK110: field "metadata.version": must be a string (got float)
    hint: quote `1.0` so that YAML reads it as a string: `version: "1.0"`

$ sk-lint verify --harness claude,codex skills/pdf-tools   # after the fix
skills/pdf-tools: ok
claude 2.1.352: loaded
codex 0.180.0: loaded
```

This is real output, trimmed and with the paths shortened. `sk-lint` prints full
paths.

## Install

> [!NOTE]
> There is no tagged release yet. Homebrew, the release downloads, and `v0.1.0`
> in the examples below work after the first one. Until then, use `go install`.

| Method | Command |
| --- | --- |
| Homebrew (macOS and Linux) | `brew install rdegges/tap/sk-lint` |
| Go 1.26 or newer | `go install github.com/rdegges/sk-lint@latest` |
| Binary, `.deb`, or `.rpm` | Download it from [Releases](https://github.com/rdegges/sk-lint/releases) |

In CI, use the [GitHub Action](#github-action) or the
[pre-commit hook](#pre-commit).

## Quickstart

1. Lint every skill in your repository. This needs no other tools.

   ```
   sk-lint lint .
   ```

2. Prove that one skill loads in each harness you have installed. This needs no
   login and makes no model call.

   ```
   sk-lint verify --harness all path/to/skill
   ```

## GitHub Action

```yaml
name: Skills
on: pull_request

permissions:
  contents: read

jobs:
  sk-lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: rdegges/sk-lint@v0.1.0
        with:
          version: v0.1.0
```

Findings show up as annotations on the pull request, and errors fail the job.
The action needs no token and no permission beyond `contents: read`.

| Input | Default | What it does |
| --- | --- | --- |
| `mode` | `lint` | `lint` or `verify` |
| `path` | `.` | A `SKILL.md`, a skill folder, or a repository. `verify` takes one skill. |
| `format` | `github` | `text`, `json`, `github`, or `sarif`. Only for `lint`. |
| `output-file` | | Writes the `json` or `sarif` report to this file, not to the log |
| `harness` | | Harnesses for `verify`, such as `claude,codex` or `all` |
| `require` | | Harnesses that must report `loaded` |
| `live` | `false` | `true` passes `--live` to `verify`. It needs credentials and can cost money. |
| `version` | `latest` | The `sk-lint` release to install |

The outputs are `exit-code` and `version`.

`version` is separate from the `@ref` of the action. `latest` is the newest
release that is not a prerelease, so set a tag if you want the same rules on
every run. The action checks each download against the release's
`checksums.txt`. `version: local` builds the action's own source with Go. It
works before the first release:

```yaml
      - uses: rdegges/sk-lint@main
        with:
          version: local
```

The action runs on Linux and macOS (x64 and arm64) and on Windows (x64). On
other runners, it stops with an error.

To send findings to GitHub code scanning, give the job
`security-events: write` and upload the SARIF file:

```yaml
      - uses: rdegges/sk-lint@v0.1.0
        with:
          format: sarif
          output-file: sk-lint.sarif
      - uses: github/codeql-action/upload-sarif@v4
        if: ${{ !cancelled() }}
        with:
          sarif_file: sk-lint.sarif
```

`mode: verify` does not install harness CLIs. Install them in an earlier step,
and use `require` so that a missing one fails the job:

```yaml
      - run: npm install -g @anthropic-ai/claude-code
      - uses: rdegges/sk-lint@v0.1.0
        with:
          mode: verify
          harness: claude
          require: claude
          path: skills/pdf-tools
```

Do not run `verify` on pull requests from people you do not trust. See
[SECURITY.md](SECURITY.md#running-verify-safely).

## pre-commit

Add this to `.pre-commit-config.yaml`. Before the first release, set `rev` to a
commit SHA.

```yaml
repos:
  - repo: https://github.com/rdegges/sk-lint
    rev: v0.1.0
    hooks:
      - id: sk-lint
```

The hook runs when a commit touches a `SKILL.md` or a file in a `skills/`
folder, and then lints the whole repository. To lint one folder, set
`args: [path/to/skills]`.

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
harness this build knows about. Today that list is `claude`, `codex`,
`cursor`, `opencode`, and `pi`.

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

Verification runs in a temporary workspace and leaves your real harness
settings alone. By default it needs no login, no API key, and no paid model
call. `--live` adds a short model session, which needs credentials and can cost
money.

[docs/harnesses.md](docs/harnesses.md) lists the exact checks for each harness,
how to install each CLI, and what `--live` needs.

`verify` starts real harness CLIs, and they inherit your environment. For
skills you do not trust, use `lint`, and read
[SECURITY.md](SECURITY.md#running-verify-safely) first.

## Releases

Pushing a tag such as `v0.1.0` runs the release workflow. It runs the full CI
workflow first and publishes nothing if a check fails. GoReleaser then builds
static binaries for Linux (`amd64` and `arm64`), macOS (`amd64` and `arm64`),
Windows (`amd64`), and FreeBSD (`amd64` and `arm64`). The GitHub Release gets
those binaries in archives (`tar.gz` on Unix, `zip` on Windows), a SHA256
`checksums.txt`, and Linux `.deb` and `.rpm` packages.

You can also run the Release workflow by hand from the Actions tab. A manual
run builds a snapshot and stops there.

The same tag updates the Homebrew formula in
[rdegges/homebrew-tap](https://github.com/rdegges/homebrew-tap). That push needs
the `HOMEBREW_TAP_GITHUB_TOKEN` Actions secret, a token that can write to the
tap. The release stops before it publishes anything if the secret is missing. A
prerelease tag such as `v0.2.0-rc.1` does not change the formula.

Scoop and Winget are described in `.goreleaser.yaml` and left turned off. Each
one needs its own repo (a Scoop bucket and a Winget package fork) and a token
that can write to it.

`sk-lint --version` prints the tag, commit, and date of a release binary. A
binary you build yourself prints `dev`.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) covers the dev setup, new rules, and new
harnesses. Report security problems privately, as
[SECURITY.md](SECURITY.md) describes.

## License

MIT. See the `LICENSE` file.
