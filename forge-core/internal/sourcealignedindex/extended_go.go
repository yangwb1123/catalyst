package sourcealignedindex

import (
	"bytes"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/projectsnapshot"
)

func (p *ExtendedProjection) refreshGo(previous *ExtendedProjection, request ExtendedRequest,
	entries []projectsnapshot.Entry) (bool, error) {
	value, err := gopackagedependencyobservationproducer.DecodeProduction(request.GoProduction)
	if err != nil {
		return false, fmt.Errorf("extended source index Go production: %w", err)
	}
	observation := value.Package()
	if observation.GraphObservation.Producer.RunID != p.view.RunID {
		return false, fmt.Errorf("extended source index Go run does not match the source capture")
	}
	p.goScope = visibleGoScope{
		directory: observation.ParametersManifest.ModuleDirectory,
		nested:    slices.Clone(observation.GraphObservation.Module.NestedModules),
	}
	if err := validateVisibleGoSelection(entries, p.goScope, request.GoFiles); err != nil {
		return false, err
	}
	p.goSeal = value.SHA256()
	if previous != nil && previous.goSeal == p.goSeal &&
		slices.EqualFunc(previous.goSources, request.GoFiles, equalGoPreimage) {
		p.goView, p.goSources, p.goComposite = previous.goView, previous.goSources, previous.goComposite
		return true, nil
	}
	p.goComposite, err = buildGoComposite(request, p.view.ProjectID)
	if err != nil {
		return false, err
	}
	p.goView, err = p.goComposite.JSON()
	if err != nil {
		return false, err
	}
	p.goSources = make([]golexicalhttp.SourceFile, len(request.GoFiles))
	for i, chosen := range request.GoFiles {
		p.goSources[i] = golexicalhttp.SourceFile{Path: chosen.Path, Content: bytes.Clone(chosen.Content)}
	}
	return false, nil
}

func equalGoPreimage(left, right golexicalhttp.SourceFile) bool {
	return left.Path == right.Path && bytes.Equal(left.Content, right.Content)
}

func buildGoComposite(request ExtendedRequest, projectID string) (*golexicalhttp.CompositeProjection, error) {
	bound, err := golexicalhttp.Bind(request.GoProduction, request.GoFiles)
	if err != nil {
		return nil, fmt.Errorf("extended source index Go bind: %w", err)
	}
	extracted, err := golexicalhttp.Extract(bound, projectID)
	if err != nil {
		return nil, fmt.Errorf("extended source index Go extraction: %w", err)
	}
	composed, err := golexicalhttp.Compose(extracted)
	if err != nil {
		return nil, fmt.Errorf("extended source index Go composition: %w", err)
	}
	return composed, nil
}
