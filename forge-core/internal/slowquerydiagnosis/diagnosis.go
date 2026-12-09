package slowquerydiagnosis

type diagnosis struct {
	Counterfactual string       `json:"counterfactual"`
	Experiment     experiment   `json:"experiment"`
	Hypotheses     []hypothesis `json:"hypotheses"`
	Options        []string     `json:"options"`
	Owner          string       `json:"owner"`
	Problem        string       `json:"problem"`
	Status         string       `json:"status"`
}

type hypothesis struct {
	Description  string `json:"description"`
	Discriminate string `json:"discriminate_with"`
	ID           string `json:"id"`
}

type experiment struct {
	AbortConditions  []string `json:"abort_conditions"`
	Environment      string   `json:"environment"`
	ExpectedLearning string   `json:"expected_learning"`
	Guardrails       []string `json:"guardrails"`
	Measurements     []string `json:"measurements"`
	Rollback         string   `json:"rollback"`
	TargetP95MS      int64    `json:"target_p95_ms"`
}

func newDiagnosis(policy Policy) *diagnosis {
	return &diagnosis{
		Problem:        "The declared aggregate p95 exceeds the selected SLO. The observation does not identify a cause.",
		Owner:          policy.Owner,
		Status:         "unverified_hypotheses",
		Hypotheses:     alternativeHypotheses(),
		Counterfactual: "Compare a matched synthetic baseline with only one suspected factor varied; keep query identity, version, sample floor and workload otherwise comparable.",
		Options:        []string{"repeat_the_observation_without_a_change", "evaluate_one_factor_in_a_nonproduction_fixture"},
		Experiment:     experimentPlan(policy.SLOMS),
	}
}

func alternativeHypotheses() []hypothesis {
	return []hypothesis{
		{ID: "execution_path_or_data_shape", Description: "The operation's execution path or data distribution may have shifted.",
			Discriminate: "Compare execution summaries and sampled latency distributions with matched synthetic data."},
		{ID: "load_or_contention", Description: "Transient contention or load, rather than the operation itself, may explain the tail.",
			Discriminate: "Vary only synthetic load, compare tail latency, wait summaries and error rate."},
		{ID: "sampling_or_workload_mix", Description: "The selected samples or workload mix may not be representative.",
			Discriminate: "Repeat matched sample windows and check whether changes in case mix explain the difference."},
	}
}

func experimentPlan(targetMS int64) experiment {
	return experiment{
		Environment:      "nonproduction_only",
		ExpectedLearning: "Learn whether the tail persists under controlled conditions; do not infer a production benefit.",
		Measurements:     []string{"matched_baseline_and_trial_p95_ms", "per_trial_sample_count", "error_rate", "contention_summary"},
		TargetP95MS:      targetMS,
		Guardrails: []string{"synthetic_or_approved_sanitized_data_only", "hold_constant_all_but_one_factor",
			"require_independent_review_of_measured_results_before_considering_any_change"},
		AbortConditions: []string{"environment_or_data_scope_unverified", "safety_budget_exceeded", "baseline_and_trial_incomparable"},
		Rollback:        "Stop the experiment and discard the disposable nonproduction fixture; do not alter production state.",
	}
}
