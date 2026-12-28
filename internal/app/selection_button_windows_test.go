package app

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	runDesktopProbe()
	os.Exit(m.Run())
}
