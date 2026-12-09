// A regular test-only package keeps the runtime fixture in go test ./....
package employeescenario

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	runtimefixture "forgeos/forge-core/internal/deletionimpact/testdata/employee_runtime"
)

const (
	testReaderScope   = "forge:synthetic:employees:read"
	testHideScope     = "forge:synthetic:employees:hide"
	testListPath      = "/employees"
	testActionPath    = "/employees?id=1"
	testAuditAction   = "fixture_employee_hidden"
	testOtherTenant   = "synthetic-unrelated-tenant"
	testOtherActor    = "synthetic-unrelated-operator"
	testScenarioLimit = 15 * time.Second
)

type scenarioRig struct {
	ctx          context.Context
	db           *sql.DB
	server       *httptest.Server
	read         string
	hide         string
	otherTenant  string
	otherSubject string
}

// This intentionally executes only an isolated fixture. The hidden marker,
// scope names and checkpoint are evidence about this test, not product policy.
func TestSyntheticEmployeeLifecycle(t *testing.T) {
	rig := newScenarioRig(t)
	checkpoint := filepath.Join(t.TempDir(), "pre-action-checkpoint.db")
	if _, err := rig.db.ExecContext(rig.ctx, "VACUUM INTO ?", checkpoint); err != nil {
		t.Fatalf("write isolated pre-action checkpoint: %v", err)
	}
	if !t.Run("denied_requests_preserve_state", rig.assertDenials) {
		return
	}
	if !t.Run("authorized_action_filters_and_audits_atomically", rig.assertAuthorized) {
		return
	}
	t.Run("restore_checkpoint_preserves_pre_action_state", func(t *testing.T) {
		restored := restoreCheckpoint(t, rig.ctx, checkpoint)
		assertStoreState(t, rig.ctx, restored, 0, 0)
		assertStoreState(t, rig.ctx, rig.db, 1, 1)
	})
}

func TestSyntheticEmployeeAuditFailureRollsBack(t *testing.T) {
	rig := newScenarioRig(t)
	_, err := rig.db.ExecContext(rig.ctx, `CREATE TRIGGER reject_fixture_audit
        BEFORE INSERT ON employee_visibility_audit BEGIN SELECT RAISE(ABORT, 'fixture-only failure'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	rig.wantStatus(t, http.MethodDelete, testActionPath, rig.hide, http.StatusInternalServerError)
	rig.wantVisible(t, []int{1, 2})
	assertStoreState(t, rig.ctx, rig.db, 0, 0)
}

func newScenarioRig(t *testing.T) scenarioRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testScenarioLimit)
	t.Cleanup(cancel)
	db := openFixtureDatabase(t, ctx, filepath.Join(t.TempDir(), "fixture-live.db"), "rwc")
	if err := runtimefixture.Initialize(ctx, db); err != nil {
		t.Fatalf("initialize fixture SQLite: %v", err)
	}
	auth, token := employeeRuntimeAuthenticator(t)
	server := httptest.NewServer(auth.Handler(runtimefixture.New(db)))
	t.Cleanup(server.Close)
	return scenarioRig{ctx: ctx, db: db, server: server,
		read: token(runtimeActor, runtimeTenant, testReaderScope), hide: token(runtimeActor, runtimeTenant, testHideScope),
		otherTenant: token(runtimeActor, testOtherTenant, testHideScope), otherSubject: token(testOtherActor, runtimeTenant, testHideScope)}
}

func (r scenarioRig) assertDenials(t *testing.T) {
	for _, test := range []struct {
		label  string
		method string
		path   string
		token  string
		status int
	}{
		{"missing_token", http.MethodDelete, testActionPath, "", http.StatusUnauthorized},
		{"malformed_token", http.MethodDelete, testActionPath, "not-a-jwt", http.StatusUnauthorized},
		{"missing_action_scope", http.MethodDelete, testActionPath, r.read, http.StatusForbidden},
		{"wrong_tenant", http.MethodDelete, testActionPath, r.otherTenant, http.StatusForbidden},
		{"wrong_subject", http.MethodDelete, testActionPath, r.otherSubject, http.StatusForbidden},
		{"write_scope_does_not_allow_read", http.MethodGet, testListPath, r.hide, http.StatusForbidden},
		{"duplicate_selector", http.MethodDelete, testActionPath + "&id=2", r.hide, http.StatusBadRequest},
	} {
		t.Run(test.label, func(t *testing.T) {
			r.wantStatus(t, test.method, test.path, test.token, test.status)
			r.wantVisible(t, []int{1, 2})
			assertStoreState(t, r.ctx, r.db, 0, 0)
		})
	}
}

func (r scenarioRig) assertAuthorized(t *testing.T) {
	r.wantStatus(t, http.MethodDelete, testActionPath, r.hide, http.StatusNoContent)
	r.wantVisible(t, []int{2})
	assertStoreState(t, r.ctx, r.db, 1, 1)
	var id int
	var action string
	if err := r.db.QueryRowContext(r.ctx, `SELECT employee_id, action FROM employee_visibility_audit`).Scan(&id, &action); err != nil {
		t.Fatalf("read minimal fixture audit: %v", err)
	}
	if id != 1 || action != testAuditAction {
		t.Fatal("audit did not bind the approved fixture action to its employee id")
	}
	r.wantStatus(t, http.MethodDelete, testActionPath, r.hide, http.StatusNotFound)
	assertStoreState(t, r.ctx, r.db, 1, 1)
}

func (r scenarioRig) request(t *testing.T, method, path, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(r.ctx, method, r.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := r.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (r scenarioRig) wantStatus(t *testing.T, method, path, token string, code int) {
	t.Helper()
	res := r.request(t, method, path, token)
	defer res.Body.Close()
	if res.StatusCode != code {
		t.Fatalf("%s fixture endpoint returned %d, want %d", method, res.StatusCode, code)
	}
}

func (r scenarioRig) wantVisible(t *testing.T, want []int) {
	t.Helper()
	res := r.request(t, http.MethodGet, testListPath, r.read)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("fixture list returned %d", res.StatusCode)
	}
	var got []int
	dec := json.NewDecoder(io.LimitReader(res.Body, 1024))
	if err := dec.Decode(&got); err != nil || !slices.Equal(got, want) || dec.Decode(new(any)) != io.EOF {
		t.Fatal("fixture read response was not exactly the expected list of employee ids")
	}
}
