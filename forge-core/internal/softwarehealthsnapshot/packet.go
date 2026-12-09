// Package softwarehealthsnapshot projects bounded, caller-supplied health
// declarations. It does not observe software, authenticate evidence, or grant
// release eligibility or approval.
package softwarehealthsnapshot

const (
	PolicyAPI        = "forgeos.governance.software-health-policy/v1"
	EvidenceAPI      = "forgeos.governance.software-health-evidence/v1"
	SnapshotAPI      = "forgeos.governance.software-health-snapshot/v1"
	canonicalization = "forgeos.canonical-json/v1"
)

var dimensions = [...]string{
	"architecture", "code_quality", "documentation_knowledge", "operability",
	"performance", "reliability", "security_privacy", "test",
}

// Policy fixes one normalized score metric per dimension, all eight dimensions
// including zero-weight ones, and weights with sum 100.
type Policy struct {
	APIVersion string          `json:"api_version"`
	Dimensions []DimensionRule `json:"dimensions"`
	ProfileID  string          `json:"profile_id"`
}

type DimensionRule struct {
	Dimension string `json:"dimension"`
	MetricID  string `json:"metric_id"`
	PassScore int64  `json:"pass_score"`
	Weight    int64  `json:"weight"`
}

type Scope struct {
	Environment string `json:"environment"`
	ProjectID   string `json:"project_id"`
	ServiceID   string `json:"service_id"`
}

// Window is a nonempty half-open period in UTC Unix milliseconds.
type Window struct {
	EndUnixMS   int64 `json:"end_unix_ms"`
	StartUnixMS int64 `json:"start_unix_ms"`
}

// Subject is repeated by digest in each row so an unchanged row cannot be
// spliced into another revision or interval, even by reconstructing a packet.
type Subject struct {
	PolicySHA256   string `json:"policy_sha256"`
	RevisionSHA256 string `json:"revision_sha256"`
	Scope          Scope  `json:"scope"`
	Window         Window `json:"window"`
}

// Evidence has no authenticated statements. The evidence digests are explicit
// reference declarations, without their resource preimages or producer trust.
type Evidence struct {
	APIVersion string            `json:"api_version"`
	AsOfUnixMS int64             `json:"as_of_unix_ms"`
	Blockers   []CriticalBlocker `json:"critical_blockers"`
	Metrics    []Metric          `json:"metrics"`
	Subject    Subject           `json:"subject"`
}

// Metric State is observed, unknown, or not_applicable. Only observed rows
// can carry a normalized score and an evidence reference/validity interval.
type Metric struct {
	Dimension        string  `json:"dimension"`
	EvidenceSHA256   *string `json:"evidence_sha256"`
	MetricID         string  `json:"metric_id"`
	ObservedAtUnixMS *int64  `json:"observed_at_unix_ms"`
	Score            *int64  `json:"score"`
	State            string  `json:"state"`
	SubjectSHA256    string  `json:"subject_sha256"`
	ValidUntilUnixMS *int64  `json:"valid_until_unix_ms"`
}

// CriticalBlocker is a separately supplied open redline, not inferred from a
// score or automatically cleared by an absent or stale metric.
type CriticalBlocker struct {
	Dimension      string `json:"dimension"`
	EvidenceSHA256 string `json:"evidence_sha256"`
	FindingID      string `json:"finding_id"`
	Severity       string `json:"severity"`
	SubjectSHA256  string `json:"subject_sha256"`
}
