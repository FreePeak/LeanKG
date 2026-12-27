// Package dock is invented sample code for the callers truth test.
package dock

import "example.org/depot/depot"

var weigher = depot.Weigh

// Load hands a parcel to any carrier.
func Load(c depot.Carrier, p depot.Parcel) { c.Carry(p) }

// Night loads one parcel on a cart from inside a closure.
func Night() {
	cart := &depot.Cart{}
	run := func() { Load(cart, depot.Parcel{Weight: depot.Count(3)}) }
	run()
}

// Sort asks each parcel how heavy it is.
func Sort(ps []*depot.Parcel) (n int) {
	for _, p := range ps {
		if p.Heavy() {
			n += weigher(*p)
		}
	}
	return n
}

// Direct calls the concrete method.
func Direct(c *depot.Cart) { c.Carry(depot.Parcel{}) }
