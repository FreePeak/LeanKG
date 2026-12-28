package core

// Watch calls git each time a relation query asks git, and scan with the files
// parsed each time it reads the script files.
func Watch(e *Engine, git func(), scan func(parses int)) { e.onGit, e.onScan = git, scan }

// RenderRelations is the compact answer of res.
func RenderRelations(verb, symbol string, res Relations) string {
	return renderRelations(verb, symbol, CompactStyle{}, res)
}

// NearFiles sets how many script files of a name one round of a question reads.
func NearFiles(e *Engine, n int) { e.nearFiles = n }
