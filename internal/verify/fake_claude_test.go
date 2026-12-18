package verify

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if fake := fakeHarnessMain(os.Args[1:]); fake >= 0 {
		os.Exit(fake)
	}
	os.Exit(m.Run())
}
