// Package depot is invented sample code for the callers truth test.
package depot

// Parcel is one item in the depot.
type Parcel struct{ Weight int }

// Heavy reports whether the parcel needs two people.
func (p *Parcel) Heavy() bool { return p.Weight > limit() }

// Split cuts the parcel; its own method is not a caller of the type.
func (p *Parcel) Split() Parcel { return Parcel{Weight: p.Weight / 2} }

func limit() int { return 20 }

// Carrier moves parcels.
type Carrier interface {
	Carry(p Parcel)
}

// Cart is a Carrier.
type Cart struct{ load int }

// Carry puts a parcel on the cart.
func (c *Cart) Carry(p Parcel) { c.load += p.Weight }

// Count walks down to zero; the recursion is not a caller.
func Count(n int) int {
	if n <= 0 {
		return 0
	}
	return 1 + Count(n-1)
}

// Weigh is passed around as a value.
func Weigh(p Parcel) int { return p.Weight }
