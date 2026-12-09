// Package reflectionoutcome compares only exact, declared bounded aggregate
// outcome observations. A descriptive delta or one success never establishes
// cause, verifies a release, or promotes a policy or rule.
package reflectionoutcome

const (
	RequestAPI       = "forgeos.governance.declared-reflection-outcome-request/v1"
	reportAPI        = "forgeos.governance.declared-reflection-outcome-assessment/v1"
	Canonicalization = "forgeos.canonical-json/v1"
	maxRequest       = 32 << 10
	maxReport        = 8 << 10
	maxMillis        = 253402300799999
	maxHorizon       = 366 * 24 * 60 * 60 * 1000
	maxValue         = 1_000_000_000_000
)

// Binding names one declared immutable release/task/change/transaction and
// artifact. The Capsule reference is unresolved, not authenticated or followed.
type Binding struct {
	ArtifactSHA256        string `json:"artifact_sha256"`
	ChangeID              string `json:"change_id"`
	ContextSHA256         string `json:"context_sha256"`
	DecisionCapsuleSHA256 string `json:"decision_capsule_sha256"`
	DeploymentSHA256      string `json:"deployment_sha256"`
	ProjectID             string `json:"project_id"`
	ReleaseID             string `json:"release_id"`
	ServiceID             string `json:"service_id"`
	TaskID                string `json:"task_id"`
	TransactionSHA256     string `json:"transaction_sha256"`
}

// Policy contains explicit evaluation thresholds, not an adopted policy or a
// proxy for production currentness. Duration and time fields are Unix ms.
type Policy struct {
	MaximumBaselineAgeMS    int64 `json:"maximum_baseline_age_ms"`
	MaximumObservationLagMS int64 `json:"maximum_observation_lag_ms"`
	MinimumSamples          int64 `json:"minimum_samples"`
	WindowDurationMS        int64 `json:"window_duration_ms"`
}

// Observation stores a single aggregate value. It carries declared evidence
// and confounder labels, not raw users, SQL, logs, or an executable experiment.
type Observation struct {
	Aggregation    string   `json:"aggregation"`
	Binding        Binding  `json:"binding"`
	ConfounderRefs []string `json:"confounder_refs"`
	Confounding    string   `json:"confounding"`
	Coverage       string   `json:"coverage"`
	DataQuality    string   `json:"data_quality"`
	EvidenceSHA256 string   `json:"evidence_sha256"`
	MetricID       string   `json:"metric_id"`
	ObservedAtMS   int64    `json:"observed_at_unix_ms"`
	SampleCount    int64    `json:"sample_count"`
	Unit           string   `json:"unit"`
	Value          int64    `json:"value"`
	WindowEndMS    int64    `json:"window_end_unix_ms"`
	WindowStartMS  int64    `json:"window_start_unix_ms"`
}

// Request explicitly selects a bounded observation horizon. Either
// observation can be absent; absent/late/poor evidence is not a zero metric.
type Request struct {
	APIVersion       string       `json:"api_version"`
	AsOfUnixMS       int64        `json:"as_of_unix_ms"`
	Baseline         *Observation `json:"baseline"`
	Binding          Binding      `json:"binding"`
	Canonicalization string       `json:"canonicalization"`
	Current          *Observation `json:"current"`
	Policy           Policy       `json:"policy"`
	ReleasedAtUnixMS int64        `json:"released_at_unix_ms"`
}
