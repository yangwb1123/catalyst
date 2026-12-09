// Package slowquerydiagnosis projects a bounded, caller-supplied query latency
// observation into nonproduction diagnostic intent. It does not collect or
// authenticate telemetry, establish causality, or authorize or run experiments.
package slowquerydiagnosis

const (
	PolicyAPIVersion      = "forgeos.governance.slow-query-diagnosis-policy/v1"
	ObservationAPIVersion = "forgeos.governance.aggregate-query-latency-observation/v1"
	ReportAPIVersion      = "forgeos.governance.slow-query-diagnosis/v1"
	Aggregation           = "p95_nearest_rank"
	Metric                = "query_latency"
	Unit                  = "ms"
	Sensitivity           = "aggregate_no_query_text"
)

const (
	maxPolicyBytes      = 4 << 10
	maxObservationBytes = 64 << 10
	maxReportBytes      = 32 << 10
	maxBuckets          = 512
	maxSampleCount      = 1_000_000
	maxWindowMS         = 24 * 60 * 60 * 1000
	maxAgeMS            = 7 * maxWindowMS
	maxLatencyMS        = maxWindowMS
	maxTimestampMS      = 253_402_300_799_999
)

// Scope denotes one exact declared deployment and normalized query fingerprint
// without a SQL string, query parameter, URL, or connection reference.
type Scope struct {
	DeploymentSHA256 string `json:"deployment_sha256"`
	Environment      string `json:"environment"`
	ProjectID        string `json:"project_id"`
	QueryFingerprint string `json:"query_fingerprint_sha256"`
	ServiceID        string `json:"service_id"`
	Version          string `json:"version"`
}

// Window is the declared half-open aggregation interval [start_ms, end_ms).
type Window struct {
	EndMS   int64 `json:"end_ms"`
	StartMS int64 `json:"start_ms"`
}

// Policy specifies one selected scope, an owner, freshness, and the threshold.
// Its digest is an integrity reference, not evidence of policy authority.
type Policy struct {
	APIVersion     string `json:"api_version"`
	MaxAgeMS       int64  `json:"max_age_ms"`
	MinSampleCount int64  `json:"min_sample_count"`
	Owner          string `json:"owner"`
	Scope          Scope  `json:"scope"`
	SLOMS          int64  `json:"slo_ms"`
}

// Bucket represents exact counts of declared integral millisecond durations,
// not an estimated quantile or counts of the upper ends of latency ranges.
type Bucket struct {
	Count     int64 `json:"count"`
	LatencyMS int64 `json:"latency_ms"`
}

// Evidence binds the exact aggregate to the observation's scope and window.
// A digest match does not authenticate the source or verify production data.
type Evidence struct {
	BindingSHA256 string   `json:"binding_sha256"`
	Buckets       []Bucket `json:"buckets"`
	SampleCount   int64    `json:"sample_count"`
}

// Observation holds only scoped, aggregate telemetry. Nil Evidence states an
// explicit absence of aggregate evidence and requires nil EvidenceSHA256.
type Observation struct {
	Aggregation    string    `json:"aggregation"`
	APIVersion     string    `json:"api_version"`
	Evidence       *Evidence `json:"evidence"`
	EvidenceSHA256 *string   `json:"evidence_sha256"`
	Metric         string    `json:"metric"`
	ObservedAtMS   int64     `json:"observed_at_ms"`
	PolicySHA256   string    `json:"policy_sha256"`
	Scope          Scope     `json:"scope"`
	Sensitivity    string    `json:"sensitivity"`
	Unit           string    `json:"unit"`
	Window         Window    `json:"window"`
}
