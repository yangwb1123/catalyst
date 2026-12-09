package proposalboundgrantrequestcontract_test

import (
	"encoding/json"
	"testing"

	ats "forgeos/forge-core/internal/authorizedtransactionspeccontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

var (
	_ func(any) ([]byte, error)                                             = pb.CanonicalJSON
	_ func(*pb.Request) (string, error)                                     = pb.RequestDigest
	_ func(*pb.Request) error                                               = pb.ValidateRequest
	_ func(*pb.Request) (*pb.Request, error)                                = pb.SealRequest
	_ func([]byte) (*pb.Request, error)                                     = pb.DecodeRequest
	_ func(*ats.ProjectionClosure, pb.RequestMetadata) (*pb.Request, error) = pb.DeriveRequest
	_ func(*ats.ProjectionClosure, *pb.Request) error                       = pb.ValidateRequestRelations
	_ func(json.RawMessage) (string, error)                                 = pb.GrantEnvelopeDigest
	_ func([]json.RawMessage) ([]string, error)                             = pb.ApprovalEnvelopeDigests
	_ func(*ats.ProjectionClosure, *pb.Request) (*pb.Closure, error)        = pb.DeriveClosure
	_ func(*pb.Closure) (string, error)                                     = pb.ClosureDigest
	_ func(*pb.Closure) error                                               = pb.ValidateClosure
	_ func(*pb.Closure) (*pb.Closure, error)                                = pb.SealClosure
	_ func([]byte) (*pb.Closure, error)                                     = pb.DecodeClosure
)

func TestPublicWireModelsAreExternallyConstructible(t *testing.T) {
	request := pb.Request{ApprovalRefs: []pb.ApprovalRef{}, Scope: pb.Scope{
		Allow: []pb.ScopeClause{}, Deny: []json.RawMessage{}},
		SeparationOfDuty: pb.SeparationOfDuty{RequiredDistinctions: []string{}},
	}
	closure := pb.Closure{ApprovalEnvelopeSHA256s: []string{}, ProposalBoundGrantRequest: request}
	if _, err := pb.CanonicalJSON(&closure); err != nil {
		t.Fatal(err)
	}
}
