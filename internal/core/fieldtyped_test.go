package core_test

import "github.com/FreePeak/LeanKG/internal/core"

// typedFields types in this process, as the child process of a server does.
func typedFields(e *core.Engine) *core.Engine { return core.WithFields(e, core.FieldUses) }
