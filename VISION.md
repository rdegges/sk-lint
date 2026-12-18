# Vision

I write a lot of agent skills and use them across every coding harness I touch
(Claude Code, Cursor, Grok Build, Grok Bot, OpenAI -- the whole pile). The
annoying part is that a skill can look totally fine on disk and still silently
fail to load, miss a frontmatter rule, or break in one specific harness. I built
`sk-lint` because I want a fast, reliable way to know a skill actually works
before I ship it.

`sk-lint` is a two-layer tool. The first layer is a fast static linter: it
checks `SKILL.md` frontmatter, folder structure, length limits, and spec
compliance against every harness I target. That's the fast gate you run on every
edit and every PR.

The second layer is separate verification -- the proof layer. Static analysis
can only tell you so much (plenty of skills pass schema checks and still never
get offered to the model). When you run verification, `sk-lint` actually
installs the skill into each supported harness and confirms it loads and is
usable.

One opinionated stance here: native marketplace sync is the install path, not
symlinks or custom copy scripts. `sk-lint` isn't a plugin manager and doesn't
try to manage your skills for you. It just lints them, verifies they work in the
real harnesses, and gets out of the way.
