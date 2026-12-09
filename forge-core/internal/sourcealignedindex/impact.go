package sourcealignedindex

import (
	"bytes"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
)

// ContractImpactRequest selects one exact HTTP operation and optional matching
// captured source declaration. It is not an instruction to contact any API.
type ContractImpactRequest struct {
	ProjectProduction []byte
	Selector          ContractOperation
	BindingPath       string
	BindingSource     []byte
}

// TraceContractImpact reports only paths with an explicit current-capture
// binding and exact native Go edge proofs. Missing input is an investigation
// result, never a no-impact conclusion.
func TraceContractImpact(index *ExtendedProjection, request ContractImpactRequest) ([]byte, error) {
	if index == nil || len(index.wire) == 0 || index.goComposite == nil || index.http == nil ||
		!validContractOperation(request.Selector) {
		return nil, fmt.Errorf("contract prescan requires an opaque v2 index and exact operation selector")
	}
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("contract prescan source capture: %w", err)
	}
	envelope := capture.Envelope()
	if envelope.Snapshot.ProjectID != index.view.ProjectID {
		return nil, fmt.Errorf("contract prescan captures do not declare the same project")
	}
	report := newImpactReport(index, envelope, request.Selector)
	if envelope.EnvelopeSHA256 != index.view.SourceEnvelopeSHA256 {
		report.Unknown = append(report.Unknown, "index_not_bound_to_supplied_capture")
		return sealImpact(report)
	}
	if err := appendDeclaredImpact(index, envelope.Snapshot.SourceManifest.Entries, request, &report); err != nil {
		return nil, err
	}
	return sealImpact(report)
}

func appendDeclaredImpact(index *ExtendedProjection, entries []projectsnapshot.Entry,
	request ContractImpactRequest, report *impactWire) error {
	declaration, proof, err := bindRouteDeclaration(entries, request.BindingPath, request.BindingSource)
	if err != nil {
		return err
	}
	report.Binding = proof
	contract, err := exactContractOperation(index, request.Selector)
	if err != nil {
		return err
	}
	if contract == nil {
		report.Unknown = append(report.Unknown, "contract_operation_not_observed")
		return nil
	}
	report.Contract = contract
	if proof == nil {
		report.Unknown = append(report.Unknown, "explicit_route_binding_not_observed")
		return nil
	}
	if declaration.ContractPath != contract.Path || declaration.ContractSelector != request.Selector {
		report.Unknown = append(report.Unknown, "explicit_binding_does_not_select_operation")
		return nil
	}
	trace, err := golexicalhttp.TraceComposite(index.goComposite, declaration.GoSelector)
	if err != nil {
		return fmt.Errorf("contract prescan native Go trace: %w", err)
	}
	if trace.Status != "lexical_paths_observed" || trace.Route == nil {
		report.Unknown = append(report.Unknown, "declared_go_route_not_observed")
		report.Unknown = append(report.Unknown, trace.Unknown...)
		return nil
	}
	return appendGoPaths(report, trace, *proof)
}

func appendGoPaths(report *impactWire, trace golexicalhttp.CompositeTrace, proof bindingProof) error {
	edge, err := declaredRouteStep(*report.Contract, trace.Route.APINodeID, proof)
	if err != nil {
		return err
	}
	report.Paths, err = rewriteNativePaths(trace, edge)
	if err != nil {
		return err
	}
	report.NativeNodes = trace.Nodes
	report.TestReferences = trace.TestReferences
	report.Unknown = append(report.Unknown, trace.Unknown...)
	report.TraceStatus = "lexical_paths_observed"
	return nil
}

// ReplayContractImpact does not parse its output argument. A matching digest
// alone cannot turn invented paths or an unsupported verdict into evidence.
func ReplayContractImpact(expected []byte, index *ExtendedProjection, request ContractImpactRequest) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected contract prescan wire is outside bounds")
	}
	wire, err := TraceContractImpact(index, request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, wire) {
		return fmt.Errorf("contract prescan is not the exact proof-bound reconstruction")
	}
	return nil
}

func sealImpact(value impactWire) ([]byte, error) {
	slices.Sort(value.Unknown)
	value.Unknown = slices.Compact(value.Unknown)
	value.ReportSHA256 = ""
	preimage, err := encodeCanonicalWire(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(impactDomain, preimage)
	return encodeCanonicalWire(value)
}
