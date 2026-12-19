package portfolioreg

import (
	"os"
	"testing"

	"github.com/FreePeak/LeanKG/internal/storetest"
)

func TestMain(m *testing.M) {
	storetest.PinProjectLayout()
	os.Exit(m.Run())
}
