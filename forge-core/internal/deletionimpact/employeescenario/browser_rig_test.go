package employeescenario

import (
	"context"
	"database/sql"
	_ "embed"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	runtimefixture "forgeos/forge-core/internal/deletionimpact/testdata/employee_runtime"
)

//go:embed testdata/employee.html
var employeeBrowserHTML []byte

//go:embed testdata/employee.js
var employeeBrowserJS []byte

type employeeBrowserRig struct {
	ctx      context.Context
	db       *sql.DB
	server   *httptest.Server
	token    func(subject, tenant, scope string) string
	requests *employeeBrowserRequestLog
}

func newEmployeeBrowserRig(t *testing.T) employeeBrowserRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 85*time.Second)
	t.Cleanup(cancel)
	db := openFixtureDatabase(t, ctx, filepath.Join(t.TempDir(), "browser-fixture.db"), "rwc")
	if runtimefixture.Initialize(ctx, db) != nil {
		t.Fatal("initialize isolated browser fixture database")
	}
	auth, token := employeeRuntimeAuthenticator(t)
	requests := &employeeBrowserRequestLog{}
	server := httptest.NewServer(employeeBrowserHandler(auth.Handler(runtimefixture.New(db)), requests))
	t.Cleanup(server.Close)
	return employeeBrowserRig{ctx: ctx, db: db, server: server, token: token, requests: requests}
}

func employeeBrowserHandler(api http.Handler, requests *employeeBrowserRequestLog) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fixture/employee":
			serveEmployeeBrowserSource(w, r, "text/html; charset=utf-8", employeeBrowserHTML)
		case "/fixture/employee.js":
			serveEmployeeBrowserSource(w, r, "text/javascript; charset=utf-8", employeeBrowserJS)
		case testListPath:
			index := requests.begin(classifyEmployeeBrowserRequest(r))
			writer := &employeeBrowserStatusWriter{ResponseWriter: w, requests: requests, index: index}
			api.ServeHTTP(writer, r)
			writer.remember(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	})
}

func serveEmployeeBrowserSource(w http.ResponseWriter, r *http.Request, mediaType string, source []byte) {
	if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.EscapedPath() != r.URL.Path {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = w.Write(source)
}

func classifyEmployeeBrowserRequest(r *http.Request) string {
	switch {
	case r.Method == http.MethodGet && r.URL.RequestURI() == testListPath:
		return "list"
	case r.Method == http.MethodDelete && r.URL.RequestURI() == testActionPath:
		return "hide"
	default:
		return "unexpected"
	}
}

type employeeBrowserAPIRequest struct {
	operation string
	status    int
}

type employeeBrowserRequestLog struct {
	mu       sync.Mutex
	rows     []employeeBrowserAPIRequest
	overflow bool
}

func (log *employeeBrowserRequestLog) begin(operation string) int {
	log.mu.Lock()
	defer log.mu.Unlock()
	if len(log.rows) == 16 {
		log.overflow = true
		return -1
	}
	index := len(log.rows)
	log.rows = append(log.rows, employeeBrowserAPIRequest{operation: operation})
	return index
}

func (log *employeeBrowserRequestLog) recordStatus(index, status int) {
	if index < 0 {
		return
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	log.rows[index].status = status
}

func (log *employeeBrowserRequestLog) length() int {
	log.mu.Lock()
	defer log.mu.Unlock()
	return len(log.rows)
}

func (log *employeeBrowserRequestLog) since(start int) ([]employeeBrowserAPIRequest, bool) {
	log.mu.Lock()
	defer log.mu.Unlock()
	return slices.Clone(log.rows[start:]), !log.overflow
}

// The ledger records the terminal status before forwarding it to the real
// socket. A fast browser follow-up cannot reorder two sequential requests.
type employeeBrowserStatusWriter struct {
	http.ResponseWriter
	requests   *employeeBrowserRequestLog
	index      int
	remembered bool
}

func (w *employeeBrowserStatusWriter) remember(status int) {
	if !w.remembered && status >= 200 {
		w.requests.recordStatus(w.index, status)
		w.remembered = true
	}
}

func (w *employeeBrowserStatusWriter) WriteHeader(status int) {
	w.remember(status)
	w.ResponseWriter.WriteHeader(status)
}

func (w *employeeBrowserStatusWriter) Write(value []byte) (int, error) {
	w.remember(http.StatusOK)
	return w.ResponseWriter.Write(value)
}
