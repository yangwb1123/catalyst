package sourcealignedindex

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagegraph"
	"forgeos/forge-core/internal/projectsnapshot"
)

// This guard detects contradicting visible regular lexical inputs. It cannot
// establish complete inventory parity: excluded/ignored paths are not all
// inspectable in ADR-0070 and the native capture uses its own source policy.
func validateVisibleGoSelection(
	entries []projectsnapshot.Entry, scope visibleGoScope,
	files []golexicalhttp.SourceFile,
) error {
	visible := visibleGoInputs(entries, scope.directory)
	plan, err := gopackagegraph.Prepare(scope.directory, visible)
	if err != nil {
		return fmt.Errorf("extended source index visible Go selection unresolved: %w", err)
	}
	if !sameRegularNestedBoundaries(visible, plan.GoModPath(), scope.nested) {
		return fmt.Errorf("extended source index Go nested-module boundaries disagree with visible inputs")
	}
	goPaths := plan.GoFilePaths()
	if len(goPaths) != plan.SelectedGoFileCount() {
		return fmt.Errorf("extended source index cannot reproduce all visible regular Go inputs")
	}
	expected := append(goPaths, plan.GoModPath())
	slices.Sort(expected)
	if len(expected) != len(files) {
		return fmt.Errorf("extended source index does not match current visible Go selection")
	}
	for i, wanted := range expected {
		if files[i].Path != wanted {
			return fmt.Errorf("extended source index does not match current visible Go selection")
		}
	}
	return nil
}

func sameRegularNestedBoundaries(
	entries []gopackagegraph.SourceEntry, selected string, observed []gopackagegraph.NestedModule,
) bool {
	expected := make([]string, 0)
	for _, entry := range entries {
		if entry.Path != selected && path.Base(entry.Path) == "go.mod" {
			expected = append(expected, entry.Path)
		}
	}
	actual := make([]string, 0, len(observed))
	for _, boundary := range observed {
		if boundary.Kind == "regular" {
			actual = append(actual, boundary.GoModPath)
		}
	}
	slices.Sort(actual)
	return slices.Equal(expected, actual)
}

func visibleGoInputs(entries []projectsnapshot.Entry, moduleDirectory string) []gopackagegraph.SourceEntry {
	result := make([]gopackagegraph.SourceEntry, 0)
	for _, entry := range entries {
		if entry.Kind != "regular" || (moduleDirectory != "." && !strings.HasPrefix(entry.Path, moduleDirectory+"/")) ||
			(!strings.HasSuffix(entry.Path, ".go") && path.Base(entry.Path) != "go.mod") {
			continue
		}
		result = append(result, gopackagegraph.SourceEntry{
			Bytes: entry.Bytes, ContentSHA256: entry.ContentSHA256, Kind: entry.Kind, Path: entry.Path,
		})
	}
	slices.SortFunc(result, func(a, b gopackagegraph.SourceEntry) int { return cmp.Compare(a.Path, b.Path) })
	return result
}

type visibleGoScope struct {
	directory string
	nested    []gopackagegraph.NestedModule
}
