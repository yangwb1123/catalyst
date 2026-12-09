// Package releaseworkflowlexical projects a closed checked-in ForgeOS Deploy
// planning workflow profile from exact captured source. It is not a deployment
// manifest, observed rollout, evaluator, or approval.
package releaseworkflowlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	wireAPI      = "forgeos.governance.source-bound-release-workflow-declarations/v1"
	wireDomain   = "forgeos.governance.source-bound-release-workflow-declarations.v1\x00"
	maxWireBytes = 32 << 10
)

type projectionWire struct {
	APIVersion                    string              `json:"api_version"`
	ApprovalStatus                string              `json:"approval_status"`
	Atomic                        bool                `json:"atomic"`
	Canonicalization              string              `json:"canonicalization"`
	DeclarationsSHA256            string              `json:"declarations_sha256"`
	DeploymentEnvironmentCoverage string              `json:"deployment_environment_coverage"`
	DeploymentStatus              string              `json:"deployment_status"`
	ExternalApplicationStatus     string              `json:"external_application_status"`
	FreshnessStatus               string              `json:"freshness_status"`
	OutputExistenceStatus         string              `json:"output_existence_status"`
	Profile                       string              `json:"profile"`
	ProjectID                     string              `json:"project_id"`
	ReleaseWorkflowCoverage       string              `json:"release_workflow_coverage"`
	RunID                         string              `json:"run_id"`
	Source                        sourceEvidence      `json:"source"`
	SystemKnowledgeStatus         string              `json:"system_knowledge_status"`
	Workflow                      workflowDeclaration `json:"workflow"`
}

// Project binds the exact fixed-path regular source in an ADR-0070 capture
// before extracting workflow declarations. It accepts bytes only; it never
// reads a path, evaluates the gate, executes a step, or inspects output files.
func Project(projectProduction, raw []byte) ([]byte, error) {
	bound, err := bindSource(projectProduction, raw)
	if err != nil {
		return nil, err
	}
	workflow, err := extractWorkflow(bound.raw)
	if err != nil {
		return nil, err
	}
	return seal(projectionWire{
		APIVersion: wireAPI, ApprovalStatus: "not_observed", Canonicalization: "forgeos.canonical-json/v1",
		DeploymentEnvironmentCoverage: "not_observed", DeploymentStatus: "not_observed",
		ExternalApplicationStatus: "not_observed", FreshnessStatus: "unknown",
		OutputExistenceStatus: "not_observed", Profile: "forgeos-closed-deploy-planning-workflow-v1",
		ProjectID: bound.projectID, ReleaseWorkflowCoverage: "partial", RunID: bound.runID,
		Source: bound.evidence, SystemKnowledgeStatus: "unknown", Workflow: workflow,
	})
}

// Replay requires the byte-for-byte cold reconstruction of the projection.
// The expected wire never supplies a source or authority fact.
func Replay(expected, projectProduction, raw []byte) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("deploy workflow expected wire is outside profile bounds")
	}
	actual, err := Project(projectProduction, raw)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("deploy workflow declaration projection is not the exact replay")
	}
	return nil
}

func seal(value projectionWire) ([]byte, error) {
	value.DeclarationsSHA256 = ""
	preimage, err := encode(value)
	if err != nil {
		return nil, err
	}
	hasher := sha256.New()
	_, _ = hasher.Write([]byte(wireDomain))
	_, _ = hasher.Write(preimage)
	value.DeclarationsSHA256 = hex.EncodeToString(hasher.Sum(nil))
	return encode(value)
}

func encode(value projectionWire) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("deploy workflow projection exceeds wire bound")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func rawDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
