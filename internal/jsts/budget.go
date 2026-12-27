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

	// The shape of one file, each at least twice the most that a project of
	// 5,000 files has (brackets 46 deep, 357,000 tokens, 75,000 uses, 535
	// definitions), so only generated text passes them. Past one, the resolver's work and memory on
	// the file are what these keep bounded.
	maxDepth  = 256 // brackets inside each other
	maxTokens = 3 << 18
	maxRefs   = 1 << 18 // uses
	maxDefs   = 5000    // definitions
	// maxSegs is the steps of one chain whose calls may register: reading what
	// each is made on walks the chain, so it bounds the square of that.
	maxSegs = 4096
)

// bound gives the file up when n of something passes limit.
func bound(n, limit int) {
	if n > limit {
		panic("jsts: file past its bounds")
	}
}

type budget struct{ left int }

// spend takes n steps; Parse recovers the panic of an empty budget.
func (b *budget) spend(n int) {
	if b.left -= n; b.left < 0 {
		panic("jsts: parse budget spent")
	}
}
