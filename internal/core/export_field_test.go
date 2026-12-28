package core

// ProjectDirOf is where the project of e is.
func ProjectDirOf(e *Engine) string { return e.projectDir }

// WithFields makes e type its struct fields with run.
func WithFields(e *Engine, run FieldRunner) *Engine {
	e.fields = run
	return e
}
