package metrics

import (
	"testing"

	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// Questions differ in size by a factor of ten, so the median of one arm can fall
// far while the total hardly moves. The panel carries the mean, whose change is
// the change of the total.
func TestControlledPanelCarriesTheChangeOfTheTotal(t *testing.T) {
	var runs []telemetry.ABRun
	for task, tokens := range map[string][2]int64{"small": {100, 90}, "middle": {200, 95}, "large": {1000, 1000}} {
		runs = append(runs, telemetry.ABRun{Task: task, Arm: "without", Tokens: tokens[0]}, telemetry.ABRun{Task: task, Arm: "with", Tokens: tokens[1]})
	}
	got := controlledPanel(runs)[0]
	if got.Without.Mean*3 != 1300 || got.With.Mean*3 != 1185 {
		t.Fatalf("mean without %v, with %v; want the totals 1300 and 1185 over 3 questions", got.Without.Mean, got.With.Mean)
	}
}
