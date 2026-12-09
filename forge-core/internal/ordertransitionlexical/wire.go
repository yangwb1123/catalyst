package ordertransitionlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/sourceevidence"
)

const (
	orderRuleAPI     = "forgeos.governance.source-bound-go-order-transition/v1"
	orderRuleDomain  = "forgeos.governance.source-bound-go-order-transition.v1\x00"
	maxOrderRuleWire = 256 << 10
)

type sourceSpan struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

type machineRule struct {
	AggregateDefinition  sourceSpan       `json:"aggregate_definition"`
	DefaultDeny          sourceSpan       `json:"default_deny"`
	FunctionDefinition   sourceSpan       `json:"function_definition"`
	StateFieldDefinition sourceSpan       `json:"state_field_definition"`
	States               []stateFact      `json:"states"`
	Transitions          []transitionFact `json:"transitions"`
}

type stateFact struct {
	Constant   string     `json:"constant"`
	Definition sourceSpan `json:"definition"`
	Literal    sourceSpan `json:"literal"`
	Value      string     `json:"value"`
}

type transitionFact struct {
	From             string     `json:"from"`
	FromUse          sourceSpan `json:"from_use"`
	ReturnExpression sourceSpan `json:"return_expression"`
	To               string     `json:"to"`
	ToUse            sourceSpan `json:"to_use"`
}

type sourceProof struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
}

type report struct {
	APIVersion            string                `json:"api_version"`
	Atomic                bool                  `json:"atomic"`
	Authorization         string                `json:"authorization"`
	Canonicalization      string                `json:"canonicalization"`
	Capture               sourceevidence.Anchor `json:"capture"`
	FreshnessStatus       string                `json:"freshness_status"`
	OrderExecutionStatus  string                `json:"order_execution_status"`
	ReportSHA256          string                `json:"report_sha256"`
	RequiresInvestigation bool                  `json:"requires_investigation"`
	Rule                  *machineRule          `json:"rule"`
	Scope                 string                `json:"scope"`
	Selected              Selector              `json:"selected"`
	Source                sourceProof           `json:"source"`
	Status                string                `json:"status"`
	SystemImpactStatus    string                `json:"system_impact_status"`
	UnknownReasonCodes    []string              `json:"unknown_reason_codes"`
}

func newReport(capture sourceevidence.Anchor, file sourceevidence.RegularWitness, selector Selector, rule *machineRule) report {
	status := "unknown"
	reasons := []string{"order_runtime_not_observed"}
	if rule == nil {
		reasons = append(reasons, "selected_transition_rule_not_observed")
	} else {
		status = "selected_lexical_transition_rule_observed"
	}
	reasons = append(reasons, "system_impact_not_established")
	return report{
		APIVersion: orderRuleAPI, Authorization: "none", Canonicalization: "forgeos.canonical-json/v1", Capture: capture,
		FreshnessStatus: "unknown", OrderExecutionStatus: "not_observed", RequiresInvestigation: true, Rule: rule,
		Scope: "selected_go_predicate_only", Selected: selector,
		Source: sourceProof{Bytes: file.Bytes, ContentSHA256: file.ContentSHA256, EntrySHA256: file.EntrySHA256,
			Path: file.Path, PathSHA256: file.PathSHA256},
		Status: status, SystemImpactStatus: "unknown", UnknownReasonCodes: reasons,
	}
}

func sealReport(value report) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeReport(value)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, _ = h.Write([]byte(orderRuleDomain))
	_, _ = h.Write(preimage)
	value.ReportSHA256 = hex.EncodeToString(h.Sum(nil))
	return encodeReport(value)
}

func encodeReport(value report) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if out.Len() > maxOrderRuleWire+1 {
		return nil, fmt.Errorf("order transition wire exceeds its byte bound")
	}
	return bytes.TrimSuffix(out.Bytes(), []byte{'\n'}), nil
}

func rawDigest(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
