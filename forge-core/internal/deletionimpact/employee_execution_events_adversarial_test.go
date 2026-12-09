package deletionimpact

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

type probeEmployeeTestEvent struct {
	Time    string   `json:"Time"`
	Action  string   `json:"Action"`
	Package string   `json:"Package"`
	Test    string   `json:"Test,omitempty"`
	Elapsed *float64 `json:"Elapsed,omitempty"`
	Output  string   `json:"Output,omitempty"`
}

func TestEmployeeNamedEventsRequireStructuredNestedPasses(t *testing.T) {
	events, run, pass := makeEmployeeEventProbes(t)
	name := events[run].Test
	lookalike := probeEmployeeEvent("output", name)
	lookalike.Output = "--- PASS: " + name + " (0.00s)\n" +
		`{"Action":"pass","Test":"` + name + `"}` + "\n"
	valid := slices.Insert(slices.Clone(events), pass, lookalike)
	got, err := requireEmployeeNamedTestPasses(encodeEmployeeEventProbes(t, valid))
	if err != nil || !slices.Equal(got, employeeExpectedTestNames()) {
		t.Fatalf("expected the exact named passes from the complete structured stream: %v", err)
	}
	missing := slices.Replace(slices.Clone(events), pass, pass+1, lookalike)
	assertEmployeeEventProbeRejects(t, encodeEmployeeEventProbes(t, missing))
}

func TestEmployeeNamedEventsRejectWrongCoverageAndOutcomes(t *testing.T) {
	events, run, pass := makeEmployeeEventProbes(t)
	unknown := "TestUnexpectedEvidence"
	cases := []struct {
		name string
		edit func([]probeEmployeeTestEvent) []probeEmployeeTestEvent
	}{
		{"wrong named test", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent {
			e[run].Test, e[pass].Test = unknown, unknown
			return e
		}},
		{"extra named test", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent {
			return slices.Insert(e, len(e)-1, probeEmployeeEvent("run", unknown), probeEmployeeEvent("pass", unknown))
		}},
		{"missing named test", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent {
			return slices.Delete(slices.Delete(e, pass, pass+1), run, run+1)
		}},
		{"skip", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent { e[pass].Action = "skip"; return e }},
		{"fail", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent { e[pass].Action = "fail"; return e }},
		{"duplicate run", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent { return slices.Insert(e, run, e[run]) }},
		{"duplicate pass", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent { return slices.Insert(e, pass, e[pass]) }},
		{"pass before run", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent {
			e[pass], e[run] = e[run], e[pass]
			return e
		}},
		{"wrong package on pass", func(e []probeEmployeeTestEvent) []probeEmployeeTestEvent {
			e[pass].Package += "/lookalike"
			return e
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			changed := test.edit(slices.Clone(events))
			assertEmployeeEventProbeRejects(t, encodeEmployeeEventProbes(t, changed))
		})
	}
}

func TestEmployeeNamedEventsRejectInvalidPackageAndRecordBoundaries(t *testing.T) {
	events, _, pass := makeEmployeeEventProbes(t)
	for _, test := range []struct {
		name   string
		events []probeEmployeeTestEvent
	}{
		{"missing package start", events[1:]},
		{"missing package pass", events[:len(events)-1]},
		{"second package start", slices.Insert(slices.Clone(events), 1, events[0])},
		{"early package pass with running test", slices.Insert(slices.Clone(events), pass, events[len(events)-1])},
		{"trailing structured event", append(slices.Clone(events), probeEmployeeEvent("start", ""))},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertEmployeeEventProbeRejects(t, encodeEmployeeEventProbes(t, test.events))
		})
	}
	encoded := encodeEmployeeEventProbes(t, events)
	for _, test := range []struct {
		name string
		raw  []byte
	}{
		{"missing final newline", bytes.TrimSuffix(encoded, []byte("\n"))},
		{"blank line after start", bytes.Replace(encoded, []byte("\n"), []byte("\n\n"), 1)},
		{"malformed concatenation", bytes.Replace(encoded, []byte("\n"), nil, 1)},
		{"trailing text", append(bytes.Clone(encoded), []byte("PASS\n")...)},
	} {
		t.Run(test.name, func(t *testing.T) { assertEmployeeEventProbeRejects(t, test.raw) })
	}
}

func TestEmployeeNamedEventsRejectAmbiguousOrMalformedJSONFields(t *testing.T) {
	events, _, pass := makeEmployeeEventProbes(t)
	encoded := encodeEmployeeEventProbes(t, events)
	lines := bytes.Split(encoded, []byte("\n"))
	original := lines[pass]
	cases := []struct {
		name string
		from string
		to   string
	}{
		{"duplicate Action", `"Action":"pass"`, `"Action":"pass","Action":"pass"`},
		{"null Test", `"Test":"` + events[pass].Test + `"`, `"Test":null`},
		{"object Action", `"Action":"pass"`, `"Action":{"value":"pass"}`},
		{"null Elapsed", `"Elapsed":0`, `"Elapsed":null`},
		{"negative Elapsed", `"Elapsed":0`, `"Elapsed":-1`},
		{"string Elapsed", `"Elapsed":0`, `"Elapsed":"0"`},
		{"missing Elapsed", `,"Elapsed":0`, ""},
		{"invalid Time", `"Time":"` + employeeProbeTime(pass) + `"`, `"Time":"not-a-time"`},
		{"numeric Package", `"Package":"` + employeeTestEventPackage + `"`, `"Package":15`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			changed := bytes.Replace(original, []byte(test.from), []byte(test.to), 1)
			if bytes.Equal(changed, original) {
				t.Fatal("test did not change its exact probe record")
			}
			records := slices.Clone(lines)
			records[pass] = changed
			assertEmployeeEventProbeRejects(t, bytes.Join(records, []byte("\n")))
		})
	}
}

func makeEmployeeEventProbes(t *testing.T) ([]probeEmployeeTestEvent, int, int) {
	t.Helper()
	events := []probeEmployeeTestEvent{probeEmployeeEvent("start", "")}
	open := []string{}
	for _, name := range employeeExpectedTestNames() {
		for len(open) != 0 && !strings.HasPrefix(name, open[len(open)-1]+"/") {
			events = append(events, probeEmployeeEvent("pass", open[len(open)-1]))
			open = open[:len(open)-1]
		}
		parent, nested := directEmployeeProbeParent(name)
		if (nested && (len(open) == 0 || open[len(open)-1] != parent)) || (!nested && len(open) != 0) {
			t.Fatalf("named event fixture has no preceding immediate parent: %s", name)
		}
		events = append(events, probeEmployeeEvent("run", name))
		open = append(open, name)
	}
	for i := len(open) - 1; i >= 0; i-- {
		events = append(events, probeEmployeeEvent("pass", open[i]))
	}
	events = append(events, probeEmployeeEvent("pass", ""))
	for i := 1; i+1 < len(events); i++ {
		if strings.Contains(events[i].Test, "/") && events[i].Action == "run" &&
			events[i+1].Action == "pass" && events[i].Test == events[i+1].Test {
			return events, i, i + 1
		}
	}
	t.Fatal("expected at least one nested lexical leaf in named test inventory")
	return nil, 0, 0
}

func directEmployeeProbeParent(name string) (string, bool) {
	i := strings.LastIndexByte(name, '/')
	if i >= 0 {
		return name[:i], true
	}
	return "", false
}

func probeEmployeeEvent(action, test string) probeEmployeeTestEvent {
	event := probeEmployeeTestEvent{Action: action, Package: employeeTestEventPackage, Test: test}
	if action == "pass" {
		zero := 0.0
		event.Elapsed = &zero
	}
	return event
}

func employeeProbeTime(i int) string {
	return time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC).
		Add(time.Duration(i+1) * time.Millisecond).Format(time.RFC3339Nano)
}

func encodeEmployeeEventProbes(t *testing.T, records []probeEmployeeTestEvent) []byte {
	t.Helper()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	for i, record := range records {
		record.Time = employeeProbeTime(i)
		if err := encoder.Encode(record); err != nil {
			t.Fatal(err)
		}
	}
	return buffer.Bytes()
}

func assertEmployeeEventProbeRejects(t *testing.T, raw []byte) {
	t.Helper()
	if names, err := requireEmployeeNamedTestPasses(raw); err == nil || len(names) != 0 {
		t.Fatalf("malformed or incomplete test stream exposed named passes (count=%d, err=%v)", len(names), err)
	}
}
