package memory

import (
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory/reserved"
)

// The body redaction itself is tested in internal/memory/reserved. This pins the
// link from the memory side: a bank that ReservedBank treats as isolated is the
// kind of name the telemetry writer redacts.
func TestReservedBankNameIsRedactedInBodies(t *testing.T) {
	bank := ReservedBankPrefix + "p-0123456789abcdef"
	if !ReservedBank(bank) {
		t.Fatalf("ReservedBank(%q) = false, want true", bank)
	}
	body := `{"banks":["` + bank + `"]}`
	if got := reserved.RedactBody(body); got != reserved.BodyRedaction {
		t.Fatalf("RedactBody(%q) = %q, want the marker %q", body, got, reserved.BodyRedaction)
	}
}
