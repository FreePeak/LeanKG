package metrics

import "testing"

func TestTrialWithIncompletePinsIsInvalid(t *testing.T) {
	good := func() abTrial {
		return abTrial{Arm: "with", Task: "t", N: 1, Pins: abPins{CorpusSHA: sha40,
			ToolSHAs: map[string]string{"leankg": sha40}, PromptVersion: "v1", PromptSHA256: sha64}}
	}
	if err := good().validate(); err != nil {
		t.Fatalf("complete trial refused: %v", err)
	}
	for name, breakIt := range map[string]func(*abTrial){
		"no arm":              func(r *abTrial) { r.Arm = " " },
		"no task":             func(r *abTrial) { r.Task = "" },
		"trial zero":          func(r *abTrial) { r.N = 0 },
		"short corpus sha":    func(r *abTrial) { r.Pins.CorpusSHA = "abc" },
		"no tool":             func(r *abTrial) { r.Pins.ToolSHAs = nil },
		"tool not hex":        func(r *abTrial) { r.Pins.ToolSHAs["leankg"] = "main" },
		"no prompt version":   func(r *abTrial) { r.Pins.PromptVersion = "" },
		"short prompt sha256": func(r *abTrial) { r.Pins.PromptSHA256 = sha40 },
	} {
		r := good()
		breakIt(&r)
		if r.validate() == nil {
			t.Errorf("%s: trial accepted", name)
		}
	}
}
