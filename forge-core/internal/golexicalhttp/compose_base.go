package golexicalhttp

import (
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"strings"

	"forgeos/forge-core/internal/gopackagegraph"
	"forgeos/forge-core/internal/graphsnapshot"
)

const (
	baseModuleProfile  = "go-module-path-v1"
	basePackageProfile = "go-package-module-relative-directory-name-v1"
	baseTestSetProfile = "go-test-source-set-module-relative-directory-package-name-v1"
)

type baseAnchor struct {
	id         string
	components []string
}

type baseFile struct {
	digest, role string
	size         int
	components   [3]string
}

type baseIndex struct {
	moduleID, sourceID string
	files              map[string]baseFile
	packages, testSets map[string]baseAnchor
}

// Reuse the old transform and transport exactly. The per-path index records
// its already-derived endpoints; it does not reinterpret packages or tests.
func buildCompositeBase(source *BoundSource, projectID string) (*graphsnapshot.Production, *baseIndex, error) {
	if source == nil || source.production == nil || source.selectedProductionSHA256() == "" ||
		source.production.SHA256() != source.selectedProductionSHA256() {
		return nil, nil, fmt.Errorf("composite graph requires one bound ADR-0053 production")
	}
	production := source.production
	observation := production.Package().GraphObservation
	if observation.Module.Directory != source.selectedModuleDirectory() ||
		observation.Module.ModulePath != source.selectedModulePath() {
		return nil, nil, fmt.Errorf("composite base disagrees with bound module identity")
	}
	base, err := graphsnapshot.BuildTestSource(
		production.GraphObservationJSON(), production.GraphSHA256(), observation.Producer.RunID, projectID,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("build unchanged ADR-0066 base: %w", err)
	}
	files, err := baseFileFacts(observation, source.goFiles)
	if err != nil {
		return nil, nil, err
	}
	index, err := indexCompositeBase(base.Envelope().Snapshot, observation.Module, files, projectID)
	if err != nil {
		return nil, nil, err
	}
	return base, index, nil
}

func baseFileFacts(observation gopackagegraph.Observation, raw []gopackagegraph.RegularFile) (
	map[string]baseFile, error,
) {
	retained := make(map[string]gopackagegraph.RegularFile, len(raw))
	for _, file := range raw {
		if _, duplicate := retained[file.Path]; duplicate {
			return nil, fmt.Errorf("duplicate retained source path %q", file.Path)
		}
		retained[file.Path] = file
	}
	facts := make(map[string]baseFile, len(observation.Files))
	for _, file := range observation.Files {
		selected, ok := retained[file.Path]
		_, duplicate := facts[file.Path]
		if !ok || duplicate || int64(len(selected.Content)) != file.Bytes ||
			selected.SHA256 != file.ContentSHA256 || file.PackageName == "" ||
			file.Role != "compile" && file.Role != "test" {
			return nil, fmt.Errorf("ADR-0053 file facts disagree with retained bytes for %q", file.Path)
		}
		directory, err := baseRelativeDirectory(path.Dir(file.Path), observation.Module.Directory)
		if err != nil {
			return nil, err
		}
		facts[file.Path] = baseFile{
			digest: file.ContentSHA256, role: file.Role, size: len(selected.Content),
			components: [3]string{observation.Module.ModulePath, directory, file.PackageName},
		}
	}
	return facts, nil
}

func baseRelativeDirectory(directory, moduleDirectory string) (string, error) {
	if directory == moduleDirectory {
		return ".", nil
	}
	if moduleDirectory == "." {
		return directory, nil
	}
	relative, ok := strings.CutPrefix(directory, moduleDirectory+"/")
	if !ok || relative == "" {
		return "", fmt.Errorf("ADR-0053 file directory is outside its selected module")
	}
	return relative, nil
}

func indexCompositeBase(snapshot graphsnapshot.Snapshot, module gopackagegraph.Module,
	files map[string]baseFile, projectID string,
) (*baseIndex, error) {
	if len(snapshot.Sources) != 1 || snapshot.Sources[0].SourceID == "" || snapshot.ProjectID != projectID {
		return nil, fmt.Errorf("ADR-0066 base source or project is ambiguous")
	}
	result := &baseIndex{
		sourceID: snapshot.Sources[0].SourceID, files: files,
		packages: make(map[string]baseAnchor, len(files)),
		testSets: make(map[string]baseAnchor),
	}
	seen := make(map[string]bool, len(snapshot.Nodes))
	for _, node := range snapshot.Nodes {
		if !validBaseNodeID(node) || node.ProjectID != projectID || node.IdentityNamespace != "go" ||
			seen[node.NodeID] {
			return nil, fmt.Errorf("ADR-0066 base node ID, scope or namespace is invalid")
		}
		seen[node.NodeID] = true
		if err := result.indexNode(node, module); err != nil {
			return nil, err
		}
	}
	if err := result.checkExactMembership(); err != nil {
		return nil, err
	}
	return result, nil
}

func validBaseNodeID(node graphsnapshot.Node) bool {
	sum := node.NodeIdentitySHA256
	if len(sum) != 64 || node.NodeID != "graph-node-"+sum || strings.ToLower(sum) != sum {
		return false
	}
	_, err := hex.DecodeString(sum)
	return err == nil
}

func (index *baseIndex) indexNode(node graphsnapshot.Node, module gopackagegraph.Module) error {
	switch node.NodeType {
	case "module":
		if index.moduleID != "" || !index.matchesModule(node, module) {
			return fmt.Errorf("ADR-0066 base module anchor does not match selected module")
		}
		index.moduleID = node.NodeID
		return nil
	case "package":
		if node.IdentityProfileID == basePackageProfile {
			return index.indexLocators(node, index.packages, false)
		}
	case "test":
		if node.IdentityProfileID == baseTestSetProfile {
			return index.indexLocators(node, index.testSets, true)
		}
	}
	return fmt.Errorf("unexpected ADR-0066 base node type or profile")
}

func (index *baseIndex) matchesModule(node graphsnapshot.Node, module gopackagegraph.Module) bool {
	if node.IdentityProfileID != baseModuleProfile || len(node.QualifiedNameComponents) != 1 ||
		node.QualifiedNameComponents[0] != module.ModulePath || len(node.SourceLocators) != 1 {
		return false
	}
	locator := node.SourceLocators[0]
	return locator.SourceID == index.sourceID && locator.Role == "go_mod" && locator.Path == module.GoModPath &&
		locator.ContentSHA256 != nil && *locator.ContentSHA256 == module.GoModContentSHA256
}

func (index *baseIndex) indexLocators(node graphsnapshot.Node, table map[string]baseAnchor, testOnly bool) error {
	if len(node.QualifiedNameComponents) != 3 || len(node.SourceLocators) == 0 {
		return fmt.Errorf("ADR-0066 package or test-set has no exact membership")
	}
	anchor := baseAnchor{node.NodeID, slices.Clone(node.QualifiedNameComponents)}
	for _, locator := range node.SourceLocators {
		fact, ok := index.files[locator.Path]
		_, duplicate := table[locator.Path]
		if !ok || duplicate || locator.SourceID != index.sourceID || locator.Role != fact.role ||
			testOnly && locator.Role != "test" || locator.ContentSHA256 == nil ||
			*locator.ContentSHA256 != fact.digest || !slices.Equal(anchor.components, fact.components[:]) {
			return fmt.Errorf("ambiguous or mismatched ADR-0066 membership at %q", locator.Path)
		}
		table[locator.Path] = anchor
	}
	return nil
}

func (index *baseIndex) checkExactMembership() error {
	if index.moduleID == "" || len(index.packages) != len(index.files) {
		return fmt.Errorf("ADR-0066 base lacks its module or exact Go package memberships")
	}
	for path, file := range index.files {
		_, hasTest := index.testSets[path]
		if hasTest != (file.role == "test") {
			return fmt.Errorf("ADR-0066 test source-set membership disagrees at %q", path)
		}
	}
	return nil
}

func (index *baseIndex) packageFor(proof Evidence, role string) (baseAnchor, error) {
	return index.anchorFor(proof, role, false)
}

func (index *baseIndex) testSourceFor(proof Evidence) (baseAnchor, error) {
	return index.anchorFor(proof, "test", true)
}

func (index *baseIndex) anchorFor(proof Evidence, role string, testSource bool) (baseAnchor, error) {
	if index == nil || role != "compile" && role != "test" {
		return baseAnchor{}, fmt.Errorf("ADR-0066 evidence needs an exact compile or test role")
	}
	fact, ok := index.files[proof.Path]
	if !ok || fact.role != role || fact.digest != proof.ContentSHA256 ||
		proof.StartByte < 0 || proof.EndByte <= proof.StartByte || proof.EndByte > fact.size {
		return baseAnchor{}, fmt.Errorf("evidence is not an exact %s span at %q", role, proof.Path)
	}
	table := index.packages
	if testSource {
		table = index.testSets
	}
	anchor, ok := table[proof.Path]
	if !ok {
		return baseAnchor{}, fmt.Errorf("evidence has no exact ADR-0066 endpoint at %q", proof.Path)
	}
	return baseAnchor{anchor.id, slices.Clone(anchor.components)}, nil
}
