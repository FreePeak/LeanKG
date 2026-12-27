package leankghome

import (
	"errors"
	"testing"
)

// SQLite's extended busy codes carry no SQLITE_BUSY name, only the message.
func TestIsBusyCoversExtendedBusyCodes(t *testing.T) {
	for msg, want := range map[string]bool{
		"database is locked (5) (SQLITE_BUSY)": true,
		"database is locked (261)":             true, // SQLITE_BUSY_RECOVERY
		"database is locked (517)":             true, // SQLITE_BUSY_SNAPSHOT
		"database table is locked (6)":         false,
		"no such table: x (1)":                 false,
	} {
		if got := IsBusy(errors.New(msg)); got != want {
			t.Errorf("IsBusy(%q) = %v, want %v", msg, got, want)
		}
	}
}
