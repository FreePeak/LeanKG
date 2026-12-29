package core

import (
	"os"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/storetest"
)

func TestMain(m *testing.M) {
	storetest.PinProjectLayout()
	code := m.Run()
	leankghome.RemoveTestHome()
	os.Exit(code)
}
