package store

import (
	"os"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome"
)

func TestMain(m *testing.M) {
	code := m.Run()
	leankghome.RemoveTestHome()
	os.Exit(code)
}
