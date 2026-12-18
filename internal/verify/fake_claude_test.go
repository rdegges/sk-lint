package verify

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("SK_LINT_FAKE_CLAUDE") == "1" {
		os.Exit(RunFakeClaude(os.Args[1:]))
	}
	if os.Getenv("SK_LINT_FAKE_CURSOR") == "1" {
		os.Exit(RunFakeCursor(os.Args[1:]))
	}
	if os.Getenv("SK_LINT_FAKE_PI") == "1" {
		os.Exit(RunFakePi(os.Args[1:]))
	}
	os.Exit(m.Run())
}
