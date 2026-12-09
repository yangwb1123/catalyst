package employeescenario

import (
	"encoding/json"
	"net/http"
	"os"
	"runtime"
	"slices"
	"testing"
)

type employeeBrowserPhase struct {
	branch, scopes string
	status, writes int
	visible        []int
	requests       []employeeBrowserAPIRequest
}

// TestSyntheticEmployeeBrowser uses real browser events, the fixture's
// authentication and routes, and one isolated SQLite database. Nothing in the
// test executes a product route or selects a production deletion strategy.
func TestSyntheticEmployeeBrowser(t *testing.T) {
	if os.Getenv("FORGE_EMPLOYEE_BROWSER_E2E") != "1" {
		t.Skip("not_executed: set FORGE_EMPLOYEE_BROWSER_E2E=1 and configure browser executables")
	}
	if runtime.GOOS != "linux" {
		t.Fatal("employee browser opt-in requires the reviewed Linux SQLite driver registration")
	}
	tools := employeeBrowserTools{
		python: requireEmployeeBrowserExecutable(t, "FORGE_BROWSER_PYTHON"),
		chrome: requireEmployeeBrowserExecutable(t, "FORGE_BROWSER_EXECUTABLE"),
	}
	rig := newEmployeeBrowserRig(t)
	phases := []employeeBrowserPhase{
		{
			branch: "denied", scopes: testReaderScope, status: http.StatusForbidden, visible: []int{1, 2},
			requests: []employeeBrowserAPIRequest{{"list", http.StatusOK}, {"hide", http.StatusForbidden}},
		},
		{
			branch: "allowed", scopes: testReaderScope + " " + testHideScope, status: http.StatusNoContent,
			writes: 1, visible: []int{2},
			requests: []employeeBrowserAPIRequest{{"list", http.StatusOK}, {"hide", http.StatusNoContent}, {"list", http.StatusOK}},
		},
	}
	for _, phase := range phases {
		if !t.Run(phase.branch, func(t *testing.T) { assertEmployeeBrowserPhase(t, rig, tools, phase) }) {
			return
		}
	}
}

func assertEmployeeBrowserPhase(t *testing.T, rig employeeBrowserRig, tools employeeBrowserTools, phase employeeBrowserPhase) {
	t.Helper()
	start := rig.requests.length()
	input := employeeBrowserInput{
		BaseURL: rig.server.URL, ChromePath: tools.chrome, Branch: phase.branch,
		Token: rig.token(runtimeActor, runtimeTenant, phase.scopes),
	}
	observed := runEmployeeBrowser(t, rig.ctx, tools.python, input)
	if observed.Branch != phase.branch || observed.CancelDeleteRequests != 0 || observed.ConfirmedDeleteRequests != 1 ||
		observed.DeleteStatus != phase.status || observed.GetRequests != len(phase.requests)-1 ||
		!slices.Equal(observed.VisibleEmployeeIDs, phase.visible) ||
		observed.HTMLSHA256 != employeeBrowserDigest(employeeBrowserHTML) ||
		observed.ScriptSHA256 != employeeBrowserDigest(employeeBrowserJS) {
		t.Fatal("browser observation did not match the branch, served source, requests and visible rows")
	}
	if got, bounded := rig.requests.since(start); !bounded || !slices.Equal(got, phase.requests) {
		t.Fatal("the real API request sequence and statuses did not match the browser observation")
	}
	assertStoreState(t, rig.ctx, rig.db, phase.writes, phase.writes)
	if phase.writes == 1 {
		var id int
		var action string
		query := `SELECT employee_id, action FROM employee_visibility_audit`
		if rig.db.QueryRowContext(rig.ctx, query).Scan(&id, &action) != nil || id != 1 || action != testAuditAction {
			t.Fatal("confirmed browser action did not commit its exact fixture audit")
		}
	}
	// `observed` is a validated closed object, not raw subprocess output.
	sanitized, err := json.Marshal(observed)
	if err != nil {
		t.Fatal("cannot serialize validated browser observation")
	}
	t.Log(string(sanitized))
}
