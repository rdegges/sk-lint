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

Print the build version:

```
./sk-lint --version
```

A binary you build yourself prints `dev`. Release binaries print the tag,
commit, and date baked in at build time.

## Releases

Pushing a tag such as `v0.1.0` runs the release workflow. GoReleaser builds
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
