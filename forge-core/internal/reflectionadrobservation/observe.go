// Package reflectionadrobservation cites one exact historical native ADR
// acceptance linked by a selected, unapplied reflection routing receipt. It
// does not submit, authorize, apply, close, or check the currentness of a route.
package reflectionadrobservation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
	"forgeos/forge-core/internal/reflectioncase"
)

const ObservationAPI = "forgeos.governance.reflection-adr-historical-observation/v1"
const maxObservationBytes = 4 << 10

// Reflection selects one routing receipt from a full independently replayable
// report. Inputs must remain stable during the call.
type Reflection struct {
	FirstPass     reflectioncase.FirstPassInput
	LockedJSON    []byte
	RoutingJSON   []byte
	Rationale     []byte
	ReportJSON    []byte
	ReceiptSHA256 string
}

// Input supplies the exact previously stored acceptance request and the
// frozen lifecycle reader's external trust and protected-path configuration.
// Neither the request nor the reflection supplies external trust.
type Input struct {
	Reflection Reflection
	Config     lifecycle.Config
	Request    lifecycle.EncodedTransitionInput
	Trust      lifecycle.ExternalTrust
}

type observation struct {
	AcceptanceID           string `json:"acceptance_id"`
	AcceptanceSHA256       string `json:"acceptance_sha256"`
	ADRID                  string `json:"adr_id"`
	APIVersion             string `json:"api_version"`
	Authorization          string `json:"authorization"`
	Canonicalization       string `json:"canonicalization"`
	Evidence               string `json:"evidence"`
	LifecycleEffect        string `json:"lifecycle_effect"`
	LifecycleEntrySHA256   string `json:"lifecycle_entry_sha256"`
	LifecycleLedgerSHA256  string `json:"lifecycle_ledger_sha256"`
	LifecycleSequence      int64  `json:"lifecycle_sequence"`
	LifecycleStateSHA256   string `json:"lifecycle_state_sha256"`
	ObservationSHA256      string `json:"observation_sha256"`
	ProposalBindingSHA256  string `json:"proposal_binding_sha256"`
	ReflectionReportSHA256 string `json:"reflection_report_sha256"`
	RouteApplied           bool   `json:"route_applied"`
	RouteDisposition       string `json:"route_disposition"`
	RouteIdempotencyKey    string `json:"route_idempotency_key"`
	RouteReceiptSHA256     string `json:"route_receipt_sha256"`
	SignedRequestSHA256    string `json:"signed_request_sha256"`
}

// Observe returns a citation only after matching native historical replay.
// The routing receipt remains unapplied. The key is correlation evidence,
// not proof that reflection submitted an ADR or caused its acceptance.
func Observe(input Input) ([]byte, error) {
	route, err := selectRoute(input.Reflection)
	if err != nil {
		return nil, err
	}
	if len(input.Request.RequestJSON) == 0 || len(input.Request.RequestJSON) > maxRequestBytes {
		return nil, fmt.Errorf("native acceptance request violates byte bounds")
	}
	requestBytes := bytes.Clone(input.Request.RequestJSON)
	request, err := parseRequest(requestBytes, route.key)
	if err != nil {
		return nil, err
	}
	stored, err := lifecycle.ReplayStored(input.Config,
		lifecycle.EncodedTransitionInput{RequestJSON: requestBytes}, input.Trust)
	if err != nil {
		return nil, fmt.Errorf("historical ADR replay failed: %w", err)
	}
	out, err := citeAcceptance(stored, requestBytes, request)
	if err != nil {
		return nil, err
	}
	out.APIVersion, out.Canonicalization = ObservationAPI, reflectioncase.Canonicalization
	out.Authorization, out.LifecycleEffect = "none", "none"
	out.Evidence, out.RouteDisposition = "historical_native_acceptance_citation_only", proposalOnly
	out.ReflectionReportSHA256, out.RouteReceiptSHA256, out.RouteIdempotencyKey = route.report, route.receipt, route.key
	projection, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	out.ObservationSHA256 = sealedSHA("forgeos.governance.reflection-adr-historical-observation.v1", projection)
	encoded, err := json.Marshal(out)
	if err != nil || len(encoded) > maxObservationBytes {
		return nil, fmt.Errorf("historical citation exceeds its wire profile")
	}
	return encoded, nil
}

func sealedSHA(domain string, payload []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain + "\x00"))
	_, _ = h.Write(payload)
	return hex.EncodeToString(h.Sum(nil))
}

func decodeSHA(value string) []byte {
	if len(value) != sha256.Size*2 {
		return nil
	}
	raw, err := hex.DecodeString(value)
	if err != nil || hex.EncodeToString(raw) != value {
		return nil
	}
	return raw
}
