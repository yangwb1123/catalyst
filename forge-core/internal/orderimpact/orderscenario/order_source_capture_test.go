package orderscenario

import (
	"bytes"
	"os/exec"
	"slices"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/ordertransitionlexical"
)

func TestCapturedOrderRuleAndDeclaredTopologyStayIndependent(t *testing.T) {
	fixture := captureOrderRuleAndTopology(t)
	ruleWire, rule := orderSourceBuildRule(t, fixture.rule)
	topologyWire, topology := orderSourceBuildTopology(t, fixture.topology)
	assertOrderSourceRule(t, fixture, rule)
	assertOrderSourceTopology(t, fixture, topology)
	// These are independent projections of one capture, not an observed
	// invocation of the event sender by the Go aggregate or a runtime edge.
	if rule.Capture.EnvelopeSHA256 != topology.SourceEnvelopeSHA256 {
		t.Fatal("rule and topology resolved different source captures")
	}
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	if _, err := exec.LookPath("git"); err == nil {
		t.Fatal("cold replay unexpectedly has Git on PATH")
	}
	if err := ordertransitionlexical.Replay(ruleWire, fixture.rule); err != nil {
		t.Fatalf("cold rule replay: %v", err)
	}
	if err := eventtopology.Replay(topologyWire, fixture.topology); err != nil {
		t.Fatalf("cold topology replay: %v", err)
	}
	if ordertransitionlexical.Replay(topologyWire, fixture.rule) == nil || eventtopology.Replay(ruleWire, fixture.topology) == nil {
		t.Fatal("shared source capture was mistaken for interchangeable evidence")
	}
}

func TestCapturedOrderSourcesRejectStaleInputsAndUnsupportedSelectors(t *testing.T) {
	fixture := captureOrderRuleAndTopology(t)
	ruleWire, _ := orderSourceBuildRule(t, fixture.rule)
	topologyWire, _ := orderSourceBuildTopology(t, fixture.topology)
	t.Run("same_size_stale_rule", func(t *testing.T) {
		stale := fixture.rule
		stale.Source = changeOrderSourceStatus(t, stale.Source)
		if got, err := ordertransitionlexical.Build(stale); got != nil || err == nil ||
			ordertransitionlexical.Replay(ruleWire, stale) == nil {
			t.Fatal("same-size stale Go source was accepted")
		}
	})
	t.Run("same_size_stale_consumer", func(t *testing.T) {
		stale := fixture.topology
		stale.Documents = slices.Clone(stale.Documents)
		stale.Documents[3].Source = changeOrderSourceStatus(t, stale.Documents[3].Source)
		if got, err := eventtopology.Build(stale); got != nil || err == nil || eventtopology.Replay(topologyWire, stale) == nil {
			t.Fatal("same-size stale consumer contract was accepted")
		}
	})
	t.Run("unobserved_rule_selector", func(t *testing.T) {
		selection := fixture.rule
		selection.Selector.Function = "PublishOrderStatusChanged"
		_, report := orderSourceBuildRule(t, selection)
		if report.Status != "unknown" || report.Rule != nil || report.OrderExecutionStatus != "not_observed" ||
			!slices.Contains(report.UnknownReasonCodes, "selected_transition_rule_not_observed") ||
			ordertransitionlexical.Replay(ruleWire, selection) == nil {
			t.Fatal("unobserved function selection was mistaken for the exact captured rule")
		}
	})
	t.Run("no_selected_registry", func(t *testing.T) {
		selection := fixture.topology
		selection.RegistryPath, selection.RegistrySource = "", nil
		_, report := orderSourceBuildTopology(t, selection)
		if len(report.ConsumerBindings) != 3 || eventtopology.Replay(topologyWire, selection) == nil {
			t.Fatal("omitting registry did not change the selected evidence")
		}
		for _, row := range report.ConsumerBindings {
			if row.Status != "unknown" || row.Binding != nil || row.ReasonCode != "registry_not_observed" {
				t.Fatalf("unselected registry implied a binding for %s: %+v", row.Role, row)
			}
		}
	})
}

func changeOrderSourceStatus(t *testing.T, raw []byte) []byte {
	t.Helper()
	stale := bytes.Replace(raw, []byte(`"paid"`), []byte(`"void"`), 1)
	if len(stale) != len(raw) || bytes.Equal(stale, raw) {
		t.Fatal("counterexample must mutate exact bytes without changing size")
	}
	return stale
}
