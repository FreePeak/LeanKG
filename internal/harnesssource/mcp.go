package harnesssource

import "errors"

func (r *run) doMCP(*item, string) error { return errors.New("MCP entries are not written yet") }
func (r *run) undoMCP(op) (bool, error) { return false, errors.New("MCP entries are not written yet") }
