package metrics

import (
	"errors"
	"fmt"
	"strings"
)

// abPins is the provenance every recorded trial must carry: the commit of the
// indexed corpus, the commit of every measured tool, and the prompt template.
type abPins struct {
	CorpusSHA     string            `json:"corpus_sha"`
	ToolSHAs      map[string]string `json:"tool_shas"`
	PromptVersion string            `json:"prompt_version"`
	PromptSHA256  string            `json:"prompt_sha256"`
}

// abTrial is one pinned A/B measurement: one arm of a task, one run.
type abTrial struct {
	Arm         string `json:"arm"`
	Task        string `json:"task"`
	N           int    `json:"trial"`
	Tokens      int    `json:"tokens"`
	ToolCalls   int    `json:"mcp_tool_count"`
	MCPAttached bool   `json:"mcp_attached"`
	Judged      bool   `json:"judged"`
	Pins        abPins `json:"pins"`
}

func (p abPins) validate() error {
	if !isHex(p.CorpusSHA, 40) {
		return errors.New("pins: corpus_sha must be a 40-hex git commit")
	}
	if len(p.ToolSHAs) == 0 {
		return errors.New("pins: at least one tool commit must be pinned")
	}
	for tool, sha := range p.ToolSHAs {
		if !isHex(sha, 40) {
			return fmt.Errorf("pins: tool %s sha must be 40-hex", tool)
		}
	}
	if !isHex(p.PromptSHA256, 64) {
		return errors.New("pins: prompt_sha256 must be 64-hex")
	}
	if strings.TrimSpace(p.PromptVersion) == "" {
		return errors.New("pins: prompt_version must name the prompt template")
	}
	return nil
}

func (t abTrial) validate() error {
	if strings.TrimSpace(t.Arm) == "" || strings.TrimSpace(t.Task) == "" || t.N < 1 {
		return errors.New("trial: arm, task and a trial number from 1 are required")
	}
	return t.Pins.validate()
}

func isHex(s string, n int) bool {
	return len(s) == n && strings.Trim(s, "0123456789abcdef") == ""
}
