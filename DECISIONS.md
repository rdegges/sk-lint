# Decisions

- **December 17, 2026 -- Build it in Go as a CLI.** Go gives us static binaries, free cross-compilation, and one clean artifact per platform with zero runtime dependencies.
- **December 17, 2026 -- Ship releases with GoReleaser.** It automates binary builds, checksums, and publishing to package managers in one pipeline instead of maintaining custom release scripts.
- **December 17, 2026 -- Target Linux (`amd64`/`arm64`), macOS (`amd64`/`arm64`), Windows (`amd64`), and FreeBSD from day one.** Go makes cross-compiling cheap, so covering all four platforms from the start gives maximum platform coverage right away.
- **December 17, 2026 -- Target Homebrew, Linux (`deb`/`rpm`), Scoop, and Winget from the start.** Those are where developers install CLI tools, and including Windows package managers from day one gives us full platform coverage right away.
- **December 17, 2026 -- Ship an official GitHub Action for this project.** It lowers the barrier for adoption -- CI users can reference the action directly in their workflows and run the linter or validator without installing the CLI binary themselves.
- **December 18, 2026 -- Keep Layer 2 behind `sk-lint verify --harness`.** Static lint stays the default fast path. Live harness checks are opt-in, run in an isolated temp workspace, and start with Claude Code through a registry so later harnesses can plug in without changing the CLI.
- **December 18, 2026 -- Require Go 1.26.** CI and releases read the version from `go.mod`. Go 1.22 is past end of life, and `go test -race` on current macOS arm64 runners aborts test binaries that import `net/http` because those binaries are missing `LC_UUID`. Go 1.26 is a supported release and produces loadable race-test binaries.
