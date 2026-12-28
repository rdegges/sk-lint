# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `sk-lint lint` checks a skill's `SKILL.md` against the
  [Agent Skills spec](https://agentskills.io/specification) without any other
  tools installed. ([#1], [#3])
- `lint` accepts a skill folder, a `SKILL.md`, or a repository, and checks every
  skill it finds. ([#13])
- Every lint finding has a stable rule ID, a severity, a location, and a hint.
  ([#13])
- `lint` warnings for broken links, missing files, long bodies, vague names,
  terse descriptions, and duplicate skill names. Warnings do not fail a run.
  ([#13])
- `lint --format` with `text`, `json`, `github`, and `sarif` output. ([#13])
- `sk-lint verify --harness` stages a skill in a temporary workspace and asks a
  real coding agent CLI to load it. It supports Claude Code ([#5]), Codex
  ([#8]), Pi ([#9]), OpenCode ([#10]), and Cursor / Grok Build ([#11]).
- `verify --live` adds an optional check in a real model session. It can incur
  usage. ([#5])
- `verify` reports `loaded`, `failed`, `not verified`, or `not installed` for
  each harness. ([#12])
- `verify --require` fails the run unless the named harnesses report `loaded`.
  ([#12])
- `sk-lint --version` prints the version, commit, and build date. ([#4])
- A release workflow that builds binaries for Linux, macOS, Windows, and
  FreeBSD, plus `.deb` and `.rpm` packages, when a version tag is pushed. ([#4])
- A GitHub Action that runs `lint` or `verify` in a workflow on Linux, macOS, or
  Windows. Lint findings show as annotations by default. Until a release exists,
  it needs `version: local`, which builds from source. ([#16])
- A [pre-commit](https://pre-commit.com) hook that lints every skill in the
  repository when a commit adds or changes a `SKILL.md` or a file under a
  `skills/` folder. ([#15])
- The release workflow pushes a Homebrew formula for macOS and Linux to
  [`rdegges/homebrew-tap`](https://github.com/rdegges/homebrew-tap). ([#17])
- MIT license. ([#6])

### Changed

- Building from source needs Go 1.26 or later. ([#10])
- `verify` prints `loaded` instead of `ok` when a harness loads the skill.
  ([#12])
- `verify --harness all` skips harnesses that are not installed. ([#12])
- The release workflow publishes only after the full CI workflow passes. ([#12])
- `lint` text output includes the line, column, severity, and rule ID, with a
  hint on the next line. ([#13])

### Fixed

- `lint` counts the length of `compatibility` in raw characters, including
  spaces. ([#3])
- `lint` rejects a wrongly cased file name such as `skill.md` on filesystems
  that ignore case. ([#12])
- `verify` no longer drops files that sit next to a directory symlink, and it
  prints a note for each symlink it skips. ([#12])
- `verify` keeps file modes, so staged scripts stay executable. ([#12])
- `verify` no longer reports success for a Cursor CLI that cannot list its
  loaded skills. ([#12])
- `verify` matches exact skill names for Claude Code and `--live` checks
  ([#12]), and for Cursor ([#13]).

[Unreleased]: https://github.com/rdegges/sk-lint/commits/main
[#1]: https://github.com/rdegges/sk-lint/pull/1
[#3]: https://github.com/rdegges/sk-lint/pull/3
[#4]: https://github.com/rdegges/sk-lint/pull/4
[#5]: https://github.com/rdegges/sk-lint/pull/5
[#6]: https://github.com/rdegges/sk-lint/pull/6
[#8]: https://github.com/rdegges/sk-lint/pull/8
[#9]: https://github.com/rdegges/sk-lint/pull/9
[#10]: https://github.com/rdegges/sk-lint/pull/10
[#11]: https://github.com/rdegges/sk-lint/pull/11
[#12]: https://github.com/rdegges/sk-lint/pull/12
[#13]: https://github.com/rdegges/sk-lint/pull/13
[#15]: https://github.com/rdegges/sk-lint/pull/15
[#16]: https://github.com/rdegges/sk-lint/pull/16
[#17]: https://github.com/rdegges/sk-lint/pull/17
