package jsts

// The bounds of one parse. Some inputs make the lexer back up or the parser
// look ahead again and again, so each counts its work and gives the file up
// instead of running on. They are counts, not times: a file parses or does not
// the same way on every run.
const (
	lexStepsPerByte   = 32
	parseStepsPerWord = 256
	baseSteps         = 1 << 16
	maxNesting        = 1000 // JSX elements and ${} inside each other
)

type budget struct{ left int }

// spend takes n steps; Parse recovers the panic of an empty budget.
func (b *budget) spend(n int) {
	if b.left -= n; b.left < 0 {
		panic("jsts: parse budget spent")
	}
}
