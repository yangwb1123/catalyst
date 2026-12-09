package minimalunsatisfiedcore

import (
	"fmt"
	"regexp"
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,95}$`)
var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validID(value string) bool     { return len(value) <= 96 && idPattern.MatchString(value) }
func validDigest(value string) bool { return len(value) == 64 && digestPattern.MatchString(value) }

func validateRequest(value Request) (string, error) {
	if value.APIVersion != RequestAPI || value.Canonicalization != Canonicalization {
		return "", fmt.Errorf("minimal core request uses an unsupported wire profile")
	}
	subject, err := SubjectSHA256(value.Binding, value.Candidates, value.Constraints)
	if err != nil {
		return "", err
	}
	if len(value.Evaluations) != len(value.Candidates) {
		return "", fmt.Errorf("minimal core evaluation matrix requires exactly one row per candidate")
	}
	for i, row := range value.Evaluations {
		id := value.Candidates[i].ID
		binding, err := EvaluationBindingSHA256(subject, id)
		if err != nil || row.CandidateID != id || row.BindingSHA256 != binding {
			return "", fmt.Errorf("minimal core evaluation row %d has the wrong subject or candidate binding", i)
		}
		if err := validateRow(row, value.Constraints); err != nil {
			return "", fmt.Errorf("minimal core evaluation row %d: %w", i, err)
		}
	}
	return subject, nil
}

func validateSubject(binding Binding, candidates []Candidate, constraints []Constraint) error {
	if !validID(binding.ChangeID) || !validID(binding.ProjectID) || !validID(binding.TaskID) {
		return fmt.Errorf("minimal core project, change and task identifiers must be bounded")
	}
	for _, digest := range []string{binding.ArtifactSHA256, binding.ContextSHA256, binding.PolicySHA256,
		binding.SourceSHA256, binding.WorldSHA256} {
		if !validDigest(digest) {
			return fmt.Errorf("minimal core requires declared artifact, context, policy, source and world digests")
		}
	}
	if len(candidates) == 0 || len(candidates) > maxOptions || len(constraints) == 0 || len(constraints) > maxConstraints {
		return fmt.Errorf("minimal core candidate and constraint inventories must be nonempty and bounded")
	}
	for i, item := range candidates {
		if !validID(item.ID) || !validDigest(item.SHA256) || (i > 0 && candidates[i-1].ID >= item.ID) {
			return fmt.Errorf("minimal core candidates must have exact identities in unique sorted order")
		}
	}
	return validateConstraints(constraints)
}

func validateConstraints(items []Constraint) error {
	for i, constraint := range items {
		if !validID(constraint.ID) || !validDigest(constraint.SHA256) ||
			(i > 0 && items[i-1].ID >= constraint.ID) || constraint.Enforcement != "hard_gate" {
			return fmt.Errorf("minimal core constraints must have exact hard-gate identities in unique sorted order")
		}
		switch constraint.AuthorityLevel {
		case "invariant", "contract", "policy":
		default:
			return fmt.Errorf("minimal core cannot use heuristic, suggestion or unknown hard constraints")
		}
	}
	return nil
}

func validateRow(row Evaluation, constraints []Constraint) error {
	if len(row.Results) != len(constraints) {
		return fmt.Errorf("matrix must be complete in exact constraint order")
	}
	for i, item := range row.Results {
		if item.ConstraintID != constraints[i].ID {
			return fmt.Errorf("matrix cell %d does not bind its exact constraint", i)
		}
		switch item.Status {
		case Satisfied, Unsatisfied:
			if item.EvidenceSHA256 == nil || !validDigest(*item.EvidenceSHA256) {
				return fmt.Errorf("known matrix cell %d requires a declared evidence digest", i)
			}
		case Unknown:
			if item.EvidenceSHA256 != nil {
				return fmt.Errorf("unknown matrix cell %d cannot claim an evidence digest", i)
			}
		default:
			return fmt.Errorf("matrix cell %d uses an unsupported status", i)
		}
	}
	return nil
}
