# Contributing

Bug reports, rule ideas, and new harnesses are welcome. For a large change, open
an issue first so that we can agree on the direction. [VISION.md](VISION.md)
says what `sk-lint` is for, and [DECISIONS.md](DECISIONS.md) says why it works
the way it does.

## Set up

You need the Go version in `go.mod`, or newer. Nothing else is required. The
tests use fake harness CLIs.

```
git clone https://github.com/rdegges/sk-lint
cd sk-lint
go build -o sk-lint .
./sk-lint lint path/to/skill
```

## Check your change

CI runs these on every pull request:

```
gofmt -l .              # must print nothing
go vet ./...
go mod tidy             # must not change go.mod or go.sum
go test -race ./...
```

CI also tests on Linux, macOS, and Windows, and runs `action.yml` and
`.pre-commit-hooks.yaml` on the skills in `testdata/skills`. If you change a
workflow or a script, run `actionlint` and `shellcheck scripts/action/*.sh`.

`goreleaser check` exits 2 on this repository because the Homebrew `brews` block
is deprecated. CI accepts that one notice. `.goreleaser.yaml` says why.

Some tests in `internal/verify` use a real harness CLI when it is installed, and
skip when it is not.

## Add a lint rule

A rule must come from the [Agent Skills spec](https://agentskills.io/specification)
or be advice that helps in every harness. Use an error only when a harness can
reject the skill. Advice is a warning.

1. In `internal/lint/rules.go`, add a constant and a row in `rules`. Take the
   next free number in the group: `SK0xx` files, `SK1xx` frontmatter, `SK2xx`
   body, `SK3xx` several skills together. IDs are a public interface. Never
   renumber or reuse one.
2. Report the finding from `frontmatter.go`, `body.go`, `lint.go`, or `scan.go`.
   Give it a position and a hint that says how to fix it. Use `code()` for text
   from the skill, so that it stays on one line.
3. In `internal/lint/rules_test.go`, add the rule to `TestRuleIDsAreStable` and
   `TestDiagnosticsAreComplete`. Add a test for input that must not match.
4. Add the row to the table in `README.md`. `TestREADMEListsEveryRule` compares
   it with the code.

Try the rule on real skills. A noisy warning is worse than none.

## Add a harness

A harness has to prove that the skill loaded. Prefer a command that lists the
loaded skills with no login and no model call.

1. Add `internal/verify/harness_<name>.go`. Implement the `harness` interface
   and call `registerHarness` from `init`. `harness_pi.go` is a good model.
2. Run the CLI in an isolated workspace, with `createIsolatedWorkspace` and
   `isolatedEnv`. It must never touch the user's real settings. Unless `--live`
   is set, drop the harness's API keys with `dropEnv`.
3. Report `loaded` only when the harness itself lists the skill. If it cannot
   say, report `not verified`. Compare whole names, never substrings.
4. Add a fake CLI in `fake_<name>.go`, and call it from `TestMain` in
   `main_test.go` and `internal/verify/fake_claude_test.go`. Test success, a skill
   that does not load, a missing CLI, isolation, and `--live`.
5. Add the harness to [docs/harnesses.md](docs/harnesses.md) and to the list of
   names in `README.md`.

In the pull request, include the output of a run with the real CLI.

## Pull requests

- Make one change per pull request, and add a test that fails without it.
- Say what changes and why. Include the commands you ran and their results.
- Update `README.md` and the usage text in `main.go` when behavior changes.
- Add a line to `DECISIONS.md` for a choice that people will ask about later.
- Pin GitHub Actions to a full commit SHA with a version comment.

Contributions are under the [MIT license](LICENSE).
