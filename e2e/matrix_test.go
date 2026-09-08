package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// matrixRow is one scenario's outcome for TestLive_Matrix's report.
type matrixRow struct {
	name     string
	pass     bool
	turns    int
	costUSD  float64
	failNote string
}

// TestLive_Matrix runs the headline scenario set once against a fresh
// server+chat each, and prints (and optionally persists) a compact table:
// scenario, pass/fail, turns, cost. One scenario failing does not abort the
// rest of the matrix (each runs as its own subtest); the whole test still
// fails at the end if any row failed.
func TestLive_Matrix(t *testing.T) {
	skipUnlessLive(t)

	type scenario struct {
		name string
		run  func(t *testing.T)
	}
	scenarios := []scenario{
		{"buy_simple_en", TestLive_BuySimpleEN},
		{"buy_simple_ru", TestLive_BuySimpleRU},
		{"buy_for_contact", TestLive_BuyForContact},
		{"buy_multi_objects_contacts", TestLive_BuyMultipleObjectsAndContacts},
		{"buy_grouped_per_contact", TestLive_BuyGroupedPerContact},
		{"buy_with_deadline_en", TestLive_BuyWithDeadlineEN},
		{"birthday_en", TestLive_BirthdayEN},
		{"progressive_clarification", TestLive_ProgressiveClarificationRecurrence},
		{"appointment_ambiguity", TestLive_AppointmentAmbiguity},
		{"headline_recurrence_en", TestLive_HeadlineRecurrenceEN},
		{"validation_failure_recovery", TestLive_ValidationFailureAndRecovery},
		{"clear_list_en", TestLive_ClearListEN},
	}

	model := envOr("SNEAT_AI_E2E_MODEL", defaultModel)
	var rows []matrixRow
	var anyFailed bool

	for _, sc := range scenarios {
		row := matrixRow{name: sc.name}
		t.Run(sc.name, func(subT *testing.T) {
			sc.run(subT)
			row.pass = !subT.Failed()
			lastChatMu.Lock()
			lc := lastChat[subT]
			lastChatMu.Unlock()
			if lc != nil {
				for _, m := range lc.Metrics() {
					row.turns += m.NumTurns
					row.costUSD += m.TotalCostUSD
				}
			}
		})
		if !row.pass {
			anyFailed = true
			row.failNote = "see subtest log above"
		}
		rows = append(rows, row)
	}

	printMatrix(t, model, rows)
	if os.Getenv("SNEAT_AI_E2E_WRITE_MATRIX") == "1" {
		writeMatrix(t, model, rows)
	}
	if anyFailed {
		t.Errorf("one or more matrix scenarios failed; see the table above")
	}
}

func printMatrix(t *testing.T, model string, rows []matrixRow) {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "\nScenario matrix (model=%s):\n", model)
	fmt.Fprintf(&b, "%-32s %-6s %-6s %-8s\n", "scenario", "pass", "turns", "cost")
	for _, r := range rows {
		status := "PASS"
		if !r.pass {
			status = "FAIL"
		}
		fmt.Fprintf(&b, "%-32s %-6s %-6d $%.4f\n", r.name, status, r.turns, r.costUSD)
	}
	t.Log(b.String())
}

func writeMatrix(t *testing.T, model string, rows []matrixRow) {
	t.Helper()
	path := filepath.Join(".", fmt.Sprintf("matrix-%s.md", sanitizeModelName(model)))
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Run against model=%s\n\n", model)
	fmt.Fprintf(&b, "| scenario | pass | turns | cost (USD) |\n|---|---|---|---|\n")
	for _, r := range rows {
		status := "pass"
		if !r.pass {
			status = "FAIL: " + r.failNote
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %.4f |\n", r.name, status, r.turns, r.costUSD)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Logf("writeMatrix: could not open %s: %v", path, err)
		return
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(b.String()); err != nil {
		t.Logf("writeMatrix: could not write %s: %v", path, err)
	}
}

var modelNameSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

func sanitizeModelName(model string) string {
	return modelNameSanitizer.ReplaceAllString(model, "_")
}
