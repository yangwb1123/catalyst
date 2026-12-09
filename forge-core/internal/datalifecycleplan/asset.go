package datalifecycleplan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"forgeos/forge-core/internal/sourceevidence"
)

const (
	assetAPI             = "forgeos.governance.declared-data-lifecycle/v1"
	maxAssetBytes        = 64 << 10
	maxDeclaredColumns   = 128
	maxSelectedPathBytes = 16 << 10
)

var (
	assetIDPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	identifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
)

type assetDeclaration struct {
	APIVersion string                 `json:"api_version"`
	AssetID    string                 `json:"asset_id"`
	Columns    []columnClassification `json:"columns"`
	Migration  schemaSelector         `json:"migration"`
}

type columnClassification struct {
	Classification string `json:"classification"`
	Name           string `json:"name"`
}

type schemaSelector struct {
	Constant string `json:"constant"`
	Path     string `json:"path"`
	Table    string `json:"table"`
}

func bindAsset(capture *sourceevidence.Capture, selected *DocumentInput) (*assetDeclaration, *assetEvidence, error) {
	if selected == nil {
		return nil, nil, nil
	}
	if len(selected.Source) == 0 || len(selected.Source) > maxAssetBytes ||
		len(selected.Path) > maxSelectedPathBytes || !strings.HasSuffix(selected.Path, ".json") {
		return nil, nil, fmt.Errorf("selected data lifecycle declaration is outside bounds")
	}
	witness, ok := capture.Witness(selected.Path)
	if !ok || witness.Bytes != int64(len(selected.Source)) || witness.ContentSHA256 != rawDigest(selected.Source) {
		return nil, nil, fmt.Errorf("data lifecycle declaration lacks exact regular source evidence")
	}
	var declaration assetDeclaration
	if json.Unmarshal(selected.Source, &declaration) != nil || !declaration.valid() {
		return nil, nil, fmt.Errorf("data lifecycle declaration is outside the closed vocabulary")
	}
	canonical, err := encodeCanonical(declaration)
	if err != nil || !bytes.Equal(canonical, selected.Source) {
		return nil, nil, fmt.Errorf("data lifecycle declaration is not exact canonical JSON")
	}
	status := "declared_only"
	if len(declaration.Columns) == 0 {
		status = "not_declared"
	}
	return &declaration, &assetEvidence{AssetID: declaration.AssetID, ClassificationStatus: status,
		Migration: declaration.Migration, Source: proofForWitness(witness)}, nil
}

func (d assetDeclaration) valid() bool {
	if d.APIVersion != assetAPI || !assetIDPattern.MatchString(d.AssetID) || d.Columns == nil ||
		len(d.Columns) > maxDeclaredColumns || !d.Migration.valid() {
		return false
	}
	previous := ""
	for _, column := range d.Columns {
		if column.Name <= previous || !identifierPattern.MatchString(column.Name) {
			return false
		}
		switch column.Classification {
		case "personal_data", "not_personal_data", "unknown":
		default:
			return false
		}
		previous = column.Name
	}
	return true
}

func (s schemaSelector) valid() bool {
	if !identifierPattern.MatchString(s.Constant) || s.Constant == "_" || !identifierPattern.MatchString(s.Table) ||
		len(s.Path) > maxSelectedPathBytes || !utf8.ValidString(s.Path) || utf8.RuneCountInString(s.Path) > 4096 ||
		!strings.HasSuffix(s.Path, ".rs") || strings.Contains(s.Path, "\\") || hasDrivePrefix(s.Path) {
		return false
	}
	parts := strings.Split(s.Path, "/")
	if len(parts) > 256 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	for _, ch := range s.Path {
		if unicode.IsControl(ch) || ch == 0xfeff || ch == 0x061c || ch == 0x200e || ch == 0x200f ||
			ch >= 0x2028 && ch <= 0x202e || ch >= 0x2066 && ch <= 0x2069 {
			return false
		}
	}
	return true
}

func hasDrivePrefix(path string) bool {
	return len(path) >= 2 && path[1] == ':' &&
		(path[0] >= 'A' && path[0] <= 'Z' || path[0] >= 'a' && path[0] <= 'z')
}
