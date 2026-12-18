# Decisions

- **December 17, 2026 -- Build it in Go as a CLI.** Go gives us static binaries, free cross-compilation, and one clean artifact per platform with zero runtime dependencies.
- **December 17, 2026 -- Ship releases with GoReleaser.** It automates binary builds, checksums, and publishing to package managers in one pipeline instead of maintaining custom release scripts.
- **December 17, 2026 -- Target Linux (`amd64`/`arm64`), macOS (`amd64`/`arm64`), and Windows (`amd64`), with FreeBSD later.** That covers the machines I and most users actually run today while leaving room to expand later.
- **December 17, 2026 -- Start with Homebrew and Linux (`deb`/`rpm`), then Scoop and Winget later.** Those are where developers install CLI tools first, and Windows package manager coverage can follow once the core tool works.
