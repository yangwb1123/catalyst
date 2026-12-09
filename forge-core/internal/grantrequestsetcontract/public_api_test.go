package grantrequestsetcontract_test

import (
	"encoding/json"
	"testing"

	gr "forgeos/forge-core/internal/grantrequestsetcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

var (
	_ func(any) ([]byte, error)                              = gr.CanonicalJSON
	_ func(*gr.GrantRequestSet) (string, error)              = gr.RequestSetDigest
	_ func(*gr.GrantRequestSet) error                        = gr.ValidateRequestSet
	_ func(*gr.GrantRequestSet) (*gr.GrantRequestSet, error) = gr.SealRequestSet
	_ func([]byte) (*gr.GrantRequestSet, error)              = gr.DecodeRequestSet
)

func TestPublicWireModelsAreExternallyConstructible(t *testing.T) {
	entry := gr.Entry{ProposalBoundGrantRequest: pb.Request{}, RequestedAction: json.RawMessage(`{}`),
		Transaction: kd.DecisionTransaction{}}
	value := gr.GrantRequestSet{AggregateBudget: kd.Budget{}, Attestations: kd.DecisionAttestations{},
		Bindings: pb.RequestBindings{}, Entries: []gr.Entry{entry},
		GrantRelationMatrix: []gr.GrantRelation{{RequestRole: "primary"}}}
	if _, err := gr.CanonicalJSON(&value); err != nil {
		t.Fatal(err)
	}
	if gr.SuccessMarker != "STRUCTURALLY_VALID_GRANT_REQUEST_SET_V1" {
		t.Fatalf("success marker = %q", gr.SuccessMarker)
	}
}
