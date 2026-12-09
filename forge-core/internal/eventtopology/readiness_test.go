//go:build unix

package eventtopology

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/apicontractlexical"
)

func TestAllDeclaredOrderReceiversStillDoNotEstablishEventSupport(t *testing.T) {
	proposed := proposedOrderFixture(t, true)
	var registry registryDocument
	if err := json.Unmarshal(proposed.RegistrySource, &registry); err != nil {
		t.Fatal(err)
	}
	registry.Receivers = append([]registryReceiver{{Role: "audit", Endpoint: fixtureOrderEndpoint("audit")}}, registry.Receivers...)
	var err error
	proposed.RegistrySource, err = encodeCanonical(registry)
	if err != nil {
		t.Fatal(err)
	}
	request := capturedOrderFixture(t, proposed)
	raw, report := mustBuildTopologyFixture(t, request)
	for _, role := range request.ExpectedConsumerRoles {
		assertDeclaredConsumer(t, report, role)
	}
	if report.SupportSurfaces["registry"] != "partial" || report.SupportSurfaces["schema"] != "partial" {
		t.Fatal("report did not distinguish declared registry/schema evidence from unobserved behavior")
	}
	var fabricated eventReport
	if err := json.Unmarshal(raw, &fabricated); err != nil {
		t.Fatal(err)
	}
	fabricated.EventSupportStatus, fabricated.ActualConsumerStatus = "supported", "observed"
	fabricated.Support = supportSurfaces{"observed", "observed", "observed", "observed", "observed", "observed", "observed"}
	resigned, err := sealReport(fabricated)
	if err != nil || Replay(resigned, request) == nil {
		t.Fatal("a well-formed, re-sealed assertion promoted declared relationships to event support")
	}
}

func TestTopologyReplayBindsSelectedDocumentsAndUnseenRegistryPath(t *testing.T) {
	request := capturedOrderFixture(t, proposedOrderFixture(t, true))
	raw, _ := mustBuildTopologyFixture(t, request)
	withoutUnboundAudit := request
	withoutUnboundAudit.Documents = slices.DeleteFunc(slices.Clone(request.Documents), func(d DocumentSource) bool {
		return d.Path == fixtureOrderEndpoint("audit").Path
	})
	if len(withoutUnboundAudit.Documents) != len(request.Documents)-1 || Replay(raw, withoutUnboundAudit) == nil {
		t.Fatal("unbound but selected source was not included in exact report identity")
	}
	request.RegistryPath, request.RegistrySource = "missing/selected-topology-a.json", nil
	missing, _ := mustBuildTopologyFixture(t, request)
	request.RegistryPath = "missing/selected-topology-b.json"
	if next, err := Build(request); err != nil || bytes.Equal(next, missing) || Replay(missing, request) == nil {
		t.Fatal("an unseen explicit registry path was silently replaced")
	}
}

func TestOpaqueAsyncProjectionOwnershipAndExactReplay(t *testing.T) {
	request := capturedOrderFixture(t, proposedOrderFixture(t, true))
	item := request.Documents[0]
	projection, err := apicontractlexical.ProjectAsync(request.ProjectProduction, item.Source, item.Path)
	if err != nil {
		t.Fatal(err)
	}
	first := projection.Observation()
	exact := projection.JSON()
	if len(first.Contract.Operations) != 1 || apicontractlexical.ReplayAsync(exact, request.ProjectProduction, item.Source, item.Path) != nil {
		t.Fatal("native projection did not reproduce exact path-bound declarations")
	}
	first.Contract.Operations[0].ChannelAddress = "not-the-owned-address"
	mutable := projection.JSON()
	mutable[0] ^= 1
	if projection.Observation().Contract.Operations[0].ChannelAddress == first.Contract.Operations[0].ChannelAddress ||
		!bytes.Equal(projection.JSON(), exact) ||
		apicontractlexical.ReplayAsync(mutable, request.ProjectProduction, item.Source, item.Path) == nil {
		t.Fatal("caller bypassed opaque result ownership or replay")
	}
}
