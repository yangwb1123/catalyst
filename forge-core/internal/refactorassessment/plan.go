package refactorassessment

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	planAPIVersion   = "forgeos.governance.declared-godfile-refactor-plan/v1"
	maxPlanBytes     = 128 << 10
	maxPlanSections  = 128
	maxPlanInventory = 1024
	maxPlanText      = 1024
)

// planDeclaration records authored design intent, not executed work or authority.
type planDeclaration struct {
	APIVersion       string                      `json:"api_version"`
	Characterization []characterizationCase      `json:"characterization"`
	Migration        []migrationStep             `json:"migration"`
	Patterns         []patternChoice             `json:"patterns"`
	Responsibilities []responsibilityDeclaration `json:"responsibilities"`
	Seams            []seamDeclaration           `json:"seams"`
	Selector         Selector                    `json:"selector"`
	Source           planSourceLocator           `json:"source"`
}

type characterizationCase struct {
	Expected         string   `json:"expected"`
	ID               string   `json:"id"`
	Input            string   `json:"input"`
	Methods          []string `json:"methods"`
	ResponsibilityID string   `json:"responsibility_id"`
}

type migrationStep struct {
	Checks          []string `json:"checks"`
	DependsOn       []string `json:"depends_on"`
	ID              string   `json:"id"`
	Phase           string   `json:"phase"`
	RetireWhen      string   `json:"retire_when"`
	Rollback        string   `json:"rollback"`
	RollbackTrigger string   `json:"rollback_trigger"`
	SeamID          string   `json:"seam_id"`
}

type patternChoice struct {
	Disposition string `json:"disposition"`
	Pattern     string `json:"pattern"`
	Rationale   string `json:"rationale"`
}

type responsibilityDeclaration struct {
	ChangeReason   string   `json:"change_reason"`
	Dependencies   []string `json:"dependencies"`
	ID             string   `json:"id"`
	Methods        []string `json:"methods"`
	PublicContract string   `json:"public_contract"`
	StateOwner     string   `json:"state_owner"`
}

type seamDeclaration struct {
	DependencyDirection string `json:"dependency_direction"`
	ID                  string `json:"id"`
	Input               string `json:"input"`
	Invariant           string `json:"invariant"`
	Output              string `json:"output"`
	Owner               string `json:"owner"`
	ResponsibilityID    string `json:"responsibility_id"`
	Target              string `json:"target"`
}

type planSourceLocator struct {
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
}

func decodePlan(raw []byte) (planDeclaration, error) {
	var plan planDeclaration
	if len(raw) == 0 || len(raw) > maxPlanBytes || !utf8.Valid(raw) {
		return planDeclaration{}, fmt.Errorf("declared plan must be nonempty, bounded UTF-8")
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		return planDeclaration{}, fmt.Errorf("malformed declared plan JSON")
	}
	canonical, err := encodeCanonical(plan)
	if err != nil || !bytes.Equal(raw, canonical) {
		return planDeclaration{}, fmt.Errorf("declared plan must use the exact canonical JSON schema")
	}
	if err := validatePlanShape(plan); err != nil {
		return planDeclaration{}, err
	}
	return plan, nil
}

func validatePlanShape(plan planDeclaration) error {
	if plan.APIVersion != planAPIVersion || !validPlanSource(plan.Source) || !plan.Selector.valid() {
		return fmt.Errorf("declared plan has an unsupported version or invalid source locator or selector")
	}
	if len(plan.Responsibilities) == 0 || len(plan.Responsibilities) > maxPlanSections ||
		len(plan.Seams) != len(plan.Responsibilities) ||
		len(plan.Characterization) == 0 || len(plan.Characterization) > maxPlanSections ||
		len(plan.Migration) != len(plan.Seams)+2 {
		return fmt.Errorf("declared plan section counts are incomplete or exceed their limits")
	}
	if err := validatePlanPatterns(plan.Patterns); err != nil {
		return err
	}
	if err := validatePlanResponsibilities(plan.Responsibilities); err != nil {
		return err
	}
	if err := validatePlanCases(plan.Characterization); err != nil {
		return err
	}
	if err := validatePlanSeams(plan.Seams); err != nil {
		return err
	}
	return validatePlanStepShape(plan.Migration)
}

func validPlanSource(source planSourceLocator) bool {
	digest, err := hex.DecodeString(source.ContentSHA256)
	return err == nil && len(digest) == 32 && source.ContentSHA256 == strings.ToLower(source.ContentSHA256) &&
		validSourcePath(source.Path, ".go") && !strings.HasSuffix(source.Path, "_test.go")
}

func validPlanID(value string) bool {
	if len(value) == 0 || len(value) > 64 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, c := range value[1:] {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '.' && c != '_' {
			return false
		}
	}
	return true
}

func validPlanText(values ...string) bool {
	for _, value := range values {
		if value == "" || len(value) > maxPlanText || strings.TrimSpace(value) != value || !safeAuthoredOrImportedText(value) {
			return false
		}
	}
	return true
}

func validPlanList(values []string, min, max int, validate func(string) bool) bool {
	if values == nil || len(values) < min || len(values) > max {
		return false
	}
	for i, value := range values {
		if !validate(value) || (i > 0 && values[i-1] >= value) {
			return false
		}
	}
	return true
}
