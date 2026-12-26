package verify

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if fake := fakeHarnessMain(os.Args[1:]); fake >= 0 {
		os.Exit(fake)
	}
	// Under -race every process sleeps for a second before it exits. The fake
	// harnesses are hundreds of short child processes, so turn that off there.
	os.Setenv("GORACE", "atexit_sleep_ms=0")
	os.Exit(m.Run())
}
