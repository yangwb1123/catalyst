package ordersynthetic

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
)

const maxOrderCommandBody = 4 << 10

type orderStatusRequest struct {
	CommandID       string `json:"commandId"`
	ExpectedVersion int64  `json:"expectedVersion"`
	OrderID         string `json:"orderId"`
	Status          Status `json:"status"`
}

// NewOrderFixture returns only the local scenario mux. Tests own the SQLite
// connection and any loopback server; this fixture does not start a listener.
func NewOrderFixture(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/orders/status", func(w http.ResponseWriter, r *http.Request) {
		dispatchOrder(w, r, db)
	})
	return mux
}

func dispatchOrder(w http.ResponseWriter, r *http.Request, db *sql.DB) {
	switch r.Method {
	case http.MethodPatch:
		publishOrderStatus(w, r, db)
	default:
		w.Header().Set("Allow", http.MethodPatch)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func publishOrderStatus(w http.ResponseWriter, r *http.Request, db *sql.DB) {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !orderStatusJSONMedia(r.Header) {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	request, ok := decodeOrderStatusRequest(w, r.Body)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_, err := ExecuteOrderCommand(r.Context(), db, Command{
		CommandID: request.CommandID, OrderID: request.OrderID,
		ExpectedVersion: request.ExpectedVersion, Target: request.Status,
	})
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrOrderNotFound):
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusConflict)
	}
}

func orderStatusJSONMedia(header http.Header) bool {
	values := header.Values("Content-Type")
	if len(values) != 1 || len(values[0]) > 128 {
		return false
	}
	media, params, err := mime.ParseMediaType(values[0])
	return err == nil && media == "application/json" && len(params) == 0
}

func decodeOrderStatusRequest(w http.ResponseWriter, body io.ReadCloser) (orderStatusRequest, bool) {
	if body == nil {
		return orderStatusRequest{}, false
	}
	bounded := http.MaxBytesReader(w, body, maxOrderCommandBody)
	defer bounded.Close()
	raw, err := io.ReadAll(bounded)
	if err != nil {
		return orderStatusRequest{}, false
	}
	var request orderStatusRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return orderStatusRequest{}, false
	}
	// Compare the whole original body, not only the decoded values. This
	// rejects extra, case-folded, missing or repeated fields, whitespace,
	// trailing input and alternate encodings of the admitted values.
	canonical, err := json.Marshal(request)
	return request, err == nil && bytes.Equal(raw, canonical)
}
