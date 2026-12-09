package deletionimpact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	employeeTestEventPackage   = "forgeos/forge-core/internal/deletionimpact/employeescenario"
	employeeTestTranscriptMax  = 1 << 20
	employeeTestEventMax       = 32 << 10
	employeeTestEventLimit     = 2048
	employeeLifecycleTest      = "TestSyntheticEmployeeLifecycle"
	employeeDeniedTest         = employeeLifecycleTest + "/denied_requests_preserve_state"
	employeeRetentionHoldTest  = "TestSyntheticEmployeeRetentionDeadlineBoundaryAndHold"
	employeeRetentionFactsTest = "TestSyntheticEmployeeRetentionIncompleteEvidence"
)

func employeeExpectedTestNames() []string {
	names := []string{
		employeeLifecycleTest, employeeDeniedTest,
		employeeLifecycleTest + "/authorized_action_filters_and_audits_atomically",
		employeeLifecycleTest + "/restore_checkpoint_preserves_pre_action_state",
		"TestSyntheticEmployeeAuditFailureRollsBack", employeeRetentionHoldTest, employeeRetentionFactsTest,
	}
	for _, group := range []struct {
		parent string
		leaves []string
	}{
		{employeeDeniedTest, []string{
			"missing_token", "malformed_token", "missing_action_scope", "wrong_tenant",
			"wrong_subject", "write_scope_does_not_allow_read", "duplicate_selector",
		}},
		{employeeRetentionHoldTest, []string{
			"before_deadline", "at_clearance", "at_deadline", "after_deadline",
			"hold_before_deadline", "hold_at_deadline", "hold_overrides_elapsed_deadline_and_stale_clearance", "hold_without_deadline",
		}},
		{employeeRetentionFactsTest, []string{
			"missing_employee", "missing_retention_row", "unknown_hold_despite_clearance", "no_clearance",
			"future_clearance", "nonpositive_clearance", "missing_deadline", "nonpositive_deadline",
		}},
	} {
		for _, leaf := range group.leaves {
			names = append(names, group.parent+"/"+leaf)
		}
	}
	slices.Sort(names)
	return names
}

type employeeTestEvent struct {
	action string
	test   string
}

type employeeNamedTestSequence struct {
	remaining map[string]bool
	stack     []string
	started   bool
	sealed    bool
}

// requireEmployeeNamedTestPasses validates the complete drain of a single,
// sequential, fixed go test -json selection. Its caller owns execution and
// checks the observed exit, drain state, fingerprints and source boundaries.
// Log text is never a test result and is never returned by this parser.
func requireEmployeeNamedTestPasses(stdout []byte) ([]string, error) {
	if len(stdout) == 0 || len(stdout) > employeeTestTranscriptMax || stdout[len(stdout)-1] != '\n' || !utf8.Valid(stdout) {
		return nil, fmt.Errorf("employee transcript is empty, oversized, incomplete, or not UTF-8")
	}
	names := employeeExpectedTestNames()
	sequence := employeeNamedTestSequence{remaining: make(map[string]bool, len(names))}
	for _, name := range names {
		sequence.remaining[name] = false
	}
	lineNumber := 0
	for line := range bytes.SplitSeq(stdout[:len(stdout)-1], []byte{'\n'}) {
		lineNumber++
		if len(line) == 0 || len(line) > employeeTestEventMax || lineNumber > employeeTestEventLimit {
			return nil, fmt.Errorf("employee event at line %d is outside the transcript bounds", lineNumber)
		}
		event, err := decodeEmployeeTestEvent(line)
		if err != nil {
			return nil, fmt.Errorf("employee event at line %d: %w", lineNumber, err)
		}
		if err := sequence.accept(event); err != nil {
			return nil, fmt.Errorf("employee event at line %d: %w", lineNumber, err)
		}
	}
	if !sequence.sealed {
		return nil, fmt.Errorf("employee transcript has no final package pass")
	}
	return names, nil
}

func (s *employeeNamedTestSequence) accept(event employeeTestEvent) error {
	if s.sealed {
		return fmt.Errorf("event follows the final package pass")
	}
	if event.action == "start" {
		if s.started {
			return fmt.Errorf("duplicate package start")
		}
		s.started = true
		return nil
	}
	if !s.started {
		return fmt.Errorf("event precedes the package start")
	}
	top := ""
	if len(s.stack) != 0 {
		top = s.stack[len(s.stack)-1]
	}
	switch event.action {
	case "run":
		return s.startTest(event.test, top)
	case "output":
		if event.test != "" && event.test != top {
			return fmt.Errorf("test output is not attributed to the running test")
		}
	case "pass":
		if event.test != top {
			return fmt.Errorf("pass does not close the running test")
		}
		if event.test == "" {
			if len(s.remaining) != 0 {
				return fmt.Errorf("package pass omits required named tests")
			}
			s.sealed = true
		} else {
			delete(s.remaining, top)
			s.stack = s.stack[:len(s.stack)-1]
		}
	default:
		return fmt.Errorf("unsupported event in successful employee transcript")
	}
	return nil
}

func (s *employeeNamedTestSequence) startTest(test, running string) error {
	if started, expected := s.remaining[test]; started || !expected {
		return fmt.Errorf("unexpected or duplicate named test run")
	}
	parent := ""
	if i := strings.LastIndexByte(test, '/'); i >= 0 {
		parent = test[:i]
	}
	if parent != running {
		return fmt.Errorf("test run is not nested under its running parent")
	}
	s.remaining[test] = true
	s.stack = append(s.stack, test)
	return nil
}

func decodeEmployeeTestEvent(line []byte) (employeeTestEvent, error) {
	fields, err := readEmployeeTestEventFields(line)
	if err != nil {
		return employeeTestEvent{}, err
	}
	if fields["Package"] != employeeTestEventPackage {
		return employeeTestEvent{}, fmt.Errorf("event does not belong to the selected fixture package")
	}
	if stamp, ok := fields["Time"].(string); !ok || len(stamp) > 48 || !validEmployeeEventTime(stamp) {
		return employeeTestEvent{}, fmt.Errorf("event has no valid Go timestamp")
	}
	action, _ := fields["Action"].(string)
	test, hasTest := fields["Test"].(string)
	if _, present := fields["Test"]; present && (!hasTest || test == "") {
		return employeeTestEvent{}, fmt.Errorf("event has an invalid test name")
	}
	if !validEmployeeEventShape(action, hasTest, fields) {
		return employeeTestEvent{}, fmt.Errorf("event does not match the successful fixture transcript profile")
	}
	return employeeTestEvent{action, test}, nil
}

func validEmployeeEventTime(stamp string) bool {
	_, err := time.Parse(time.RFC3339Nano, stamp)
	return err == nil
}

func validEmployeeEventShape(action string, hasTest bool, fields map[string]json.Token) bool {
	base := 3
	if hasTest {
		base++
	}
	switch action {
	case "start":
		return !hasTest && len(fields) == base
	case "run":
		return hasTest && len(fields) == base
	case "pass":
		elapsed, ok := fields["Elapsed"].(json.Number)
		value, err := strconv.ParseFloat(elapsed.String(), 64)
		return len(fields) == base+1 && ok && err == nil && value >= 0 && !strings.HasPrefix(elapsed.String(), "-")
	case "output":
		output, ok := fields["Output"].(string)
		if typ, present := fields["OutputType"]; present {
			return len(fields) == base+2 && ok && output != "" && typ == "frame"
		}
		return len(fields) == base+1 && ok && output != ""
	default:
		return false
	}
}

func readEmployeeTestEventFields(line []byte) (map[string]json.Token, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	open, err := dec.Token()
	if err != nil || open != json.Delim('{') {
		return nil, fmt.Errorf("event is not a JSON object")
	}
	fields := make(map[string]json.Token, 7)
	for dec.More() {
		key, err := dec.Token()
		name, stringKey := key.(string)
		if err != nil || !stringKey || !employeeTestEventField(name) {
			return nil, fmt.Errorf("event has an unexpected field")
		}
		if _, duplicate := fields[name]; duplicate {
			return nil, fmt.Errorf("event has a duplicate field")
		}
		value, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("event field is malformed")
		}
		switch value.(type) {
		case string, json.Number:
			fields[name] = value
		default:
			return nil, fmt.Errorf("event field is not a permitted scalar")
		}
	}
	closeObject, err := dec.Token()
	if err != nil || closeObject != json.Delim('}') {
		return nil, fmt.Errorf("event object does not close")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("event object has trailing data")
	}
	return fields, nil
}

func employeeTestEventField(name string) bool {
	switch name {
	case "Time", "Action", "Package", "Test", "Elapsed", "Output", "OutputType":
		return true
	default:
		return false
	}
}
