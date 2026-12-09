// Package employee_runtime is an explicitly executed synthetic HTTP fixture.
// It is not registered with the application server or a product delete policy.
package employee_runtime

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"forgeos/forge-core/internal/authn"
)

const (
	readScope = "forge:synthetic:employees:read"
	hideScope = "forge:synthetic:employees:hide"
)

// New returns a fixture mux for a caller-owned temporary SQLite database.
// The fixture driver wraps it with the real authenticated HTTP boundary.
func New(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/employees", func(w http.ResponseWriter, r *http.Request) { employee(w, r, db) })
	return mux
}

func employee(w http.ResponseWriter, r *http.Request, db *sql.DB) {
	switch r.Method {
	case http.MethodGet:
		listEmployees(w, r, db)
	case http.MethodDelete:
		deleteEmployee(w, r, db)
	default:
		w.Header().Set("Allow", "GET, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func listEmployees(w http.ResponseWriter, r *http.Request, db *sql.DB) {
	if !requireFixtureScope(w, r, readScope) {
		return
	}
	if r.URL.RawQuery != "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ids, err := visibleEmployees(r.Context(), db)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ids)
}

func deleteEmployee(w http.ResponseWriter, r *http.Request, db *sql.DB) {
	if !requireFixtureScope(w, r, hideScope) {
		return
	}
	id, ok := fixtureEmployeeID(r.URL.RawQuery)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	changed, err := hideFixtureEmployee(r.Context(), db, id)
	switch {
	case err != nil:
		w.WriteHeader(http.StatusInternalServerError)
	case !changed:
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func requireFixtureScope(w http.ResponseWriter, r *http.Request, scope string) bool {
	if _, ok := authn.PrincipalFromContext(r.Context()); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}
	if authn.CheckScopes(r.Context(), scope) != nil {
		w.WriteHeader(http.StatusForbidden)
		return false
	}
	return true
}

// The only selector is one literal positive decimal ID of at most three
// digits. No query parameter can provide a tenant, role, or audit identity.
func fixtureEmployeeID(raw string) (int64, bool) {
	digits, ok := strings.CutPrefix(raw, "id=")
	if !ok || len(digits) == 0 || len(digits) > 3 || digits[0] == '0' {
		return 0, false
	}
	var id int64
	for i := range len(digits) {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
		id = 10*id + int64(digits[i]-'0')
	}
	return id, true
}
