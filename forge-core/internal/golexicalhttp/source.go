package golexicalhttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"sort"

	"forgeos/forge-core/internal/gitworktreesource"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/gopackagegraph"
)

// SourceFile is a caller-supplied repository-relative path and its exact bytes.
type SourceFile struct {
	Path    string
	Content []byte
}

// BoundSource holds an ADR-0053 observation reproduced from exact supplied
// preimages. It makes no claim about present filesystem state or authority.
type BoundSource struct {
	production            *gopackagedependencyobservationproducer.Production
	goFiles               []gopackagegraph.RegularFile
	moduleDirectory       string
	modulePath            string
	productionSHA256      string
	observationDiagnostic bool
}

// Bind consumes an exact canonical ADR-0053 production and strictly path-sorted
// source preimages: the selected go.mod and every selected regular Go file.
// It performs no filesystem, clock, subprocess, environment or network reads.
// Inputs must not be concurrently mutated during binding.
func Bind(productionJSON []byte, inputs []SourceFile) (*BoundSource, error) {
	limits := gopackagegraph.ReadLimits()
	if len(inputs) == 0 || len(inputs) > limits.GoFiles+1 {
		return nil, fmt.Errorf("source input count is outside ADR-0053 bounds")
	}
	production, err := gopackagedependencyobservationproducer.DecodeProduction(productionJSON)
	if err != nil {
		return nil, fmt.Errorf("bind complete ADR-0053 production: %w", err)
	}
	value := production.Package()
	plan, err := gopackagegraph.Prepare(value.ParametersManifest.ModuleDirectory,
		bindGraphEntries(value.SourceManifest))
	if err != nil {
		return nil, fmt.Errorf("recreate ADR-0053 source plan: %w", err)
	}
	goPaths := plan.GoFilePaths()
	graph := value.GraphObservation
	if int64(len(goPaths)) != graph.Coverage.RegularGoFilesSelected {
		return nil, fmt.Errorf("selected regular Go files exceed readable ADR-0053 bounds")
	}
	selected, err := bindPreimages(inputs, goPaths, plan.GoModPath(), value.SourceManifest, limits)
	if err != nil {
		return nil, err
	}
	if err := reproduceObservation(plan, selected, graph); err != nil {
		return nil, err
	}
	return &BoundSource{
		production:            production,
		goFiles:               selected.goFiles,
		moduleDirectory:       graph.Module.Directory,
		modulePath:            graph.Module.ModulePath,
		productionSHA256:      production.SHA256(),
		observationDiagnostic: len(graph.Diagnostics) != 0,
	}, nil
}

func bindGraphEntries(manifest gitworktreesource.SourceManifest) []gopackagegraph.SourceEntry {
	entries := make([]gopackagegraph.SourceEntry, len(manifest.Entries))
	for index, item := range manifest.Entries {
		entries[index] = gopackagegraph.SourceEntry{
			Path: item.Path, Kind: item.Kind, Bytes: item.Bytes, ContentSHA256: item.ContentSHA256,
		}
	}
	return entries
}

type selectedPreimages struct {
	goMod   gopackagegraph.RegularFile
	goFiles []gopackagegraph.RegularFile
}

func bindPreimages(
	inputs []SourceFile, goPaths []string, goModPath string,
	manifest gitworktreesource.SourceManifest, limits gopackagegraph.Bounds,
) (selectedPreimages, error) {
	expected := append(slices.Clone(goPaths), goModPath)
	slices.Sort(expected)
	if len(inputs) != len(expected) {
		return selectedPreimages{}, fmt.Errorf("source inputs are not the exact selected Go and go.mod set")
	}
	selected := selectedPreimages{goFiles: make([]gopackagegraph.RegularFile, 0, len(goPaths))}
	var totalGoBytes int64
	for index, name := range expected {
		if inputs[index].Path != name || index > 0 && expected[index-1] >= name {
			return selectedPreimages{}, fmt.Errorf("source input paths are not the exact sorted selected paths")
		}
		size := int64(len(inputs[index].Content))
		maximum := limits.GoModBytes
		if name != goModPath {
			if size > limits.AggregateParserBytes-totalGoBytes {
				return selectedPreimages{}, fmt.Errorf("aggregate Go input exceeds ADR-0053 bounds")
			}
			maximum = limits.GoFileBytes
			totalGoBytes += size
		}
		fact, err := bindManifestFile(inputs[index], manifest.Entries, maximum)
		if err != nil {
			return selectedPreimages{}, err
		}
		if name == goModPath {
			selected.goMod = fact
		} else {
			selected.goFiles = append(selected.goFiles, fact)
		}
	}
	return selected, nil
}

func bindManifestFile(
	input SourceFile, entries []gitworktreesource.SourceEntry, maximum int64,
) (gopackagegraph.RegularFile, error) {
	index := sort.Search(len(entries), func(index int) bool { return entries[index].Path >= input.Path })
	if index == len(entries) || entries[index].Path != input.Path || entries[index].Kind != "regular" ||
		entries[index].ContentSHA256 == nil {
		return gopackagegraph.RegularFile{}, fmt.Errorf("planned source path has no regular manifest entry")
	}
	entry := entries[index]
	if size := int64(len(input.Content)); size > maximum || size != entry.Bytes {
		return gopackagegraph.RegularFile{}, fmt.Errorf("source path %q violates manifest size", entry.Path)
	}
	content := bytes.Clone(input.Content)
	digest := sha256.Sum256(content)
	if actual := hex.EncodeToString(digest[:]); actual != *entry.ContentSHA256 {
		return gopackagegraph.RegularFile{}, fmt.Errorf("source path %q violates manifest content digest", entry.Path)
	}
	return gopackagegraph.RegularFile{Path: entry.Path, Content: content, SHA256: *entry.ContentSHA256}, nil
}

func reproduceObservation(
	plan *gopackagegraph.Plan, selected selectedPreimages, observed gopackagegraph.Observation,
) error {
	analysis, err := gopackagegraph.Analyze(context.Background(), plan, selected.goMod, selected.goFiles)
	if err != nil {
		return fmt.Errorf("reproduce ADR-0053 observation: %w", err)
	}
	rebuilt, err := analysis.Observation(observed.ObservedAtUnixMS, observed.Producer, observed.Source)
	if err != nil {
		return fmt.Errorf("reproduce ADR-0053 observation: %w", err)
	}
	if !reflect.DeepEqual(rebuilt, observed) {
		return fmt.Errorf("supplied ADR-0053 observation differs from exact byte reconstruction")
	}
	return nil
}

// goSourceFiles returns path-sorted, defensive copies, excluding go.mod.
func (source *BoundSource) goSourceFiles() []SourceFile {
	if source == nil {
		return nil
	}
	files := make([]SourceFile, len(source.goFiles))
	for index, file := range source.goFiles {
		files[index] = SourceFile{Path: file.Path, Content: bytes.Clone(file.Content)}
	}
	return files
}

func (source *BoundSource) selectedModuleDirectory() string {
	if source == nil {
		return ""
	}
	return source.moduleDirectory
}

func (source *BoundSource) selectedModulePath() string {
	if source == nil {
		return ""
	}
	return source.modulePath
}

// selectedProductionSHA256 returns the upstream domain-separated production digest.
func (source *BoundSource) selectedProductionSHA256() string {
	if source == nil {
		return ""
	}
	return source.productionSHA256
}

// hasObservationDiagnostics is an upstream gap marker, not a completeness verdict.
func (source *BoundSource) hasObservationDiagnostics() bool {
	return source != nil && source.observationDiagnostic
}
