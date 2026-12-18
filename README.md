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

`verify` is the runtime harness check. It is not implemented yet:

```
./sk-lint verify
```

That command exits non-zero and does not report a verification result.

You can also run it without building a binary:

```
go run . lint path/to/skill
```
