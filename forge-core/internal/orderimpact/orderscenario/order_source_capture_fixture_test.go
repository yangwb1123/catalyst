package orderscenario

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/ordertransitionlexical"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourceevidence"
)

const (
	orderSourceRulePath     = "forge-core/internal/orderimpact/testdata/ordersynthetic/order_rule.go"
	orderSourceContractDir  = "docs/contracts/fixtures/order-event-topology-synthetic/"
	orderSourceRegistryPath = "forge-core/internal/orderimpact/testdata/ordersynthetic/scenario-registry.json"
	orderSourceProjectID    = "synthetic-order-rule-topology"
	orderSourceRunID        = "synthetic-order-rule-topology-fixture"
	orderSourceEventName    = "OrderStatusChanged"
	orderSourceChannel      = "order.status.changed.v1"
)

type orderSourceFixture struct {
	anchor   sourceevidence.Anchor
	rule     ordertransitionlexical.Request
	topology eventtopology.Request
}

func captureOrderRuleAndTopology(t *testing.T) orderSourceFixture {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 source capture requires Linux")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := os.OpenRoot("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	defer checkout.Close()
	rule := ordertransitionlexical.Request{SourcePath: orderSourceRulePath,
		Source: orderSourceCopyFixture(t, checkout, root, orderSourceRulePath), Selector: ordertransitionlexical.Selector{
			AggregateType: "Order", Function: "AllowsOrderTransition", StateField: "status", StatusType: "Status",
		}}
	topology := orderSourceTopologyInput(t, checkout, root)
	source, err := projectsnapshot.Capture(orderSourceCommitFixture(t, git, root), root,
		[]string{"PATH=" + filepath.Dir(git)}, orderSourceProjectID, orderSourceRunID)
	if err != nil {
		t.Fatal(err)
	}
	rule.ProjectProduction = source.JSON()
	topology.ProjectProduction = rule.ProjectProduction
	witness, err := sourceevidence.Decode(rule.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	return orderSourceFixture{anchor: witness.Anchor(), rule: rule, topology: topology}
}

func orderSourceTopologyInput(t *testing.T, checkout *os.Root, root string) eventtopology.Request {
	t.Helper()
	request := eventtopology.Request{
		RegistryPath: orderSourceRegistryPath, Sender: orderSourceEndpoint("orders"),
		ExpectedConsumerRoles: []string{"audit", "inventory", "payment"},
	}
	for _, role := range []string{"audit", "inventory", "orders", "payment"} {
		path := orderSourceEndpoint(role).Path
		request.Documents = append(request.Documents, eventtopology.DocumentSource{
			Path: path, Source: orderSourceCopyFixture(t, checkout, root, path),
		})
	}
	// The captured Audit document is deliberately omitted from this authored
	// registry, even though its declared receive and payload match the sender.
	type registryReceiver struct {
		Endpoint eventtopology.Endpoint `json:"endpoint"`
		Role     string                 `json:"role"`
	}
	var err error
	request.RegistrySource, err = json.Marshal(struct {
		APIVersion  string                 `json:"api_version"`
		EventName   string                 `json:"event_name"`
		Receivers   []registryReceiver     `json:"receivers"`
		Sender      eventtopology.Endpoint `json:"sender"`
		TransportID string                 `json:"transport_id"`
	}{"forgeos.governance.explicit-event-topology/v1", orderSourceEventName, []registryReceiver{
		{Endpoint: orderSourceEndpoint("inventory"), Role: "inventory"},
		{Endpoint: orderSourceEndpoint("payment"), Role: "payment"},
	}, request.Sender, "fixture-order-source-bus-v1"})
	if err != nil {
		t.Fatal(err)
	}
	orderSourceWriteFixture(t, root, request.RegistryPath, request.RegistrySource)
	return request
}

func orderSourceEndpoint(role string) eventtopology.Endpoint {
	operation := "onOrderStatusChanged"
	if role == "orders" {
		operation = "publishStatusChanged"
	}
	return eventtopology.Endpoint{
		ApplicationID: "urn:forgeos:fixture:" + role, OperationID: operation,
		Path: orderSourceContractDir + role + ".json",
	}
}

func orderSourceCopyFixture(t *testing.T, checkout *os.Root, root, path string) []byte {
	t.Helper()
	raw, err := checkout.ReadFile(filepath.FromSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	orderSourceWriteFixture(t, root, path, raw)
	return raw
}

func orderSourceWriteFixture(t *testing.T, root, path string, raw []byte) {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func orderSourceCommitFixture(t *testing.T, git, root string) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	orderSourceGit(t, ctx, git, root, "init", "-q", "--template=", "--object-format=sha1")
	orderSourceGit(t, ctx, git, root, "add", "--", ".")
	orderSourceGit(t, ctx, git, root, "-c", "user.name=Order Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "--no-verify", "-qm", "captured synthetic order evidence")
	return ctx
}

func orderSourceGit(t *testing.T, ctx context.Context, git, root string, args ...string) {
	t.Helper()
	command := exec.CommandContext(ctx, git, append([]string{"-C", root, "-c", "core.autocrlf=false"}, args...)...)
	command.Env = []string{
		"PATH=" + filepath.Dir(git), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z",
	}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("temporary Git fixture failed: %v: %s", err, output)
	}
}
