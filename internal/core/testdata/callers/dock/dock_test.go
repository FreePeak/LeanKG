package dock_test

import (
	"example.org/depot/depot"
	"example.org/depot/dock"
)

func exerciseDock() {
	dock.Night()
	dock.Load(&depot.Cart{}, depot.Parcel{})
}
