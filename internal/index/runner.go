package index

import "context"

// Runner indexes the tree at dir into one store, as IndexDirWith does. A
// long-living process gets one that works in a child process, because an
// extraction that runs away must end a process that can be spared. The runner
// takes the index lock of dir itself: its caller must not hold it.
type Runner func(ctx context.Context, dir string) (Result, error)
