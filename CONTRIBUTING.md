# Contributing

Bug reports, new rules, and new harnesses are welcome. For a large change, open
an issue first. [VISION.md](VISION.md) says what the project is for, and
[DECISIONS.md](DECISIONS.md) says why it works the way it does. Report security
problems as [SECURITY.md](SECURITY.md) describes.

## Build and test

You need Go 1.26 or newer. From the repository root:

```
go build -o sk-lint .
go run . lint path/to/skill
```

Run the checks that CI runs:

```
gofmt -l .
go vet ./...
go mod tidy
go test -race ./...
```

`gofmt -l .` must print nothing, and `go mod tidy` must change nothing. To use
Docker instead of a local Go:

```
docker run --rm -v "$PWD":/src -w /src golang:1.26 go test -race ./...
```

The tests need no harness CLI, login, or API key. Each harness has a fake in
`internal/verify/fake_<name>.go` that the test binary runs instead. CI also
tests on macOS and Windows, builds every release target, and checks the
GoReleaser config.

## Add or change a lint rule

- Rules follow the [Agent Skills spec](https://agentskills.io/specification).
  Do not add a rule that only one harness needs.
- An error means that the skill breaks the spec. Advice is a warning.
- Add the rule to `internal/lint/rules.go`, with a new ID. Never change or reuse
  an ID, because people store them.
- Add the same row to the rule table in `README.md`. `TestREADMEListsEveryRule`
  fails if the two differ.
- Add the rule to `TestRuleIDsAreStable` and `TestDiagnosticsAreComplete`. Every
  finding needs a hint that says how to fix it.

## Add a harness

- Implement the `harness` interface in `internal/verify/harness_<name>.go`, and
  call `registerHarness` from `init`.
- Report `loaded` only when the harness itself lists the skill. If its CLI cannot
  say, report `not verified`.
- Without `--live`, need no login and make no model call. Keep the user's real
  config out of the run.
- Add a fake CLI, and tests for a skill that loads, one that does not, and a CLI
  that is not installed. Start the fake from `TestMain` in `main_test.go` and in
  `internal/verify`.
- Document it in the harness table in `README.md` and in
  [docs/harnesses.md](docs/harnesses.md).

## Pull requests

- Make one change per pull request, and include a test for a behavior change.
- Say what changes and why. Show the command you ran and its output. If you
  tested with a real harness, give its version.
- Record a design decision as a dated line in `DECISIONS.md`.
