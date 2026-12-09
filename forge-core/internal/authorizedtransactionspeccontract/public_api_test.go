package authorizedtransactionspeccontract_test

import (
	"testing"

	ats "forgeos/forge-core/internal/authorizedtransactionspeccontract"
)

var (
	_ func(any) ([]byte, error)                                                            = ats.CanonicalJSON
	_ func(ats.ProjectionInputs) (*ats.UnsignedProjection, error)                          = ats.DeriveUnsignedProjection
	_ func(*ats.UnsignedProjection) (string, error)                                        = ats.UnsignedProjectionDigest
	_ func(*ats.UnsignedProjection, ats.ProjectionInputs) error                            = ats.ValidateUnsignedProjection
	_ func(*ats.UnsignedProjection, ats.ProjectionInputs) (*ats.UnsignedProjection, error) = ats.SealUnsignedProjection
	_ func([]byte, ats.ProjectionInputs) (*ats.UnsignedProjection, error)                  = ats.DecodeUnsignedProjection
	_ func(ats.DeclaredInputs) (*ats.ProjectionClosure, error)                             = ats.DeriveProjectionClosure
	_ func(*ats.ProjectionClosure) (string, error)                                         = ats.ProjectionClosureDigest
	_ func(*ats.ProjectionClosure) error                                                   = ats.ValidateProjectionClosure
	_ func(*ats.ProjectionClosure) (*ats.ProjectionClosure, error)                         = ats.SealProjectionClosure
	_ func([]byte) (*ats.ProjectionClosure, error)                                         = ats.DecodeProjectionClosure
)

func TestPublicWireModelsAreExternallyConstructible(t *testing.T) {
	policy := ats.ApprovalPolicy{AuthorityDomains: []string{}, RecordRefs: []ats.ApprovalRef{}}
	projection := ats.UnsignedProjection{ApprovalPolicy: policy}
	closure := ats.ProjectionClosure{UnsignedSpec: projection}
	if _, err := ats.CanonicalJSON(&closure); err != nil {
		t.Fatal(err)
	}
}
