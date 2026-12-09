package deletionimpact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

const associationAPI = "forgeos.governance.declared-delete-data-association/v1"

var (
	identifier      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	assetIdentifier = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	proofIdentifier = regexp.MustCompile(`^[a-z0-9_-]{1,160}$`)
)

type associationDeclaration struct {
	APIVersion       string                               `json:"api_version"`
	DataAsset        dataAssetLocator                     `json:"data_asset"`
	DeleteOperation  sourcealignedindex.ContractOperation `json:"delete_operation"`
	GoCallEdgeID     string                               `json:"go_call_edge_id"`
	GoTarget         goTargetProof                        `json:"go_target"`
	HTTPContract     fileLocator                          `json:"http_contract"`
	HTTPRouteBinding fileLocator                          `json:"http_route_binding"`
	SQLite           sqliteLocator                        `json:"sqlite"`
}

type dataAssetLocator struct {
	AssetID       string `json:"asset_id"`
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
}

type fileLocator struct {
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
}

type goTargetProof struct {
	Definition golexicalhttp.Evidence `json:"definition"`
	NodeID     string                 `json:"node_id"`
}

type sqliteLocator struct {
	Constant      string `json:"constant"`
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
	Table         string `json:"table"`
}

func bindAssociation(req Request, capture *sourceevidence.Capture) (*associationDeclaration, *sourceProof, error) {
	selected := req.Association
	if selected == nil {
		return nil, nil, nil
	}
	if len(selected.Source) == 0 || len(selected.Source) > 32<<10 || !validPath(selected.Path, ".json") {
		return nil, nil, fmt.Errorf("explicit delete/data association is outside bounds")
	}
	if selected.Path == req.RouteBindingPath || selected.Path == req.Index.HTTP.Path || selected.Path == req.Index.Event.Path ||
		(req.Asset != nil && selected.Path == req.Asset.Path) {
		return nil, nil, fmt.Errorf("explicit delete/data association overlaps another selected source role")
	}
	witness, ok := capture.Witness(selected.Path)
	if !ok || witness.Bytes != int64(len(selected.Source)) || witness.ContentSHA256 != rawDigest(selected.Source) {
		return nil, nil, fmt.Errorf("delete/data association lacks exact regular source evidence")
	}
	var decl associationDeclaration
	if json.Unmarshal(selected.Source, &decl) != nil || !decl.valid() {
		return nil, nil, fmt.Errorf("delete/data association is outside its closed vocabulary")
	}
	canonical, err := encodeCanonical(decl)
	if err != nil || !bytes.Equal(canonical, selected.Source) {
		return nil, nil, fmt.Errorf("delete/data association is not exact canonical JSON")
	}
	proof := proofForWitness(witness)
	return &decl, &proof, nil
}

func (d associationDeclaration) valid() bool {
	def := d.GoTarget.Definition
	return d.APIVersion == associationAPI && assetIdentifier.MatchString(d.DataAsset.AssetID) &&
		validPath(d.DataAsset.Path, ".json") && validDigest(d.DataAsset.ContentSHA256) &&
		validDeleteSelector(d.DeleteOperation) && proofIdentifier.MatchString(d.GoCallEdgeID) &&
		proofIdentifier.MatchString(d.GoTarget.NodeID) && validPath(def.Path, ".go") && validDigest(def.ContentSHA256) &&
		def.StartByte >= 0 && def.EndByte > def.StartByte && def.EndByte <= 1<<30 &&
		d.HTTPContract.valid() && d.HTTPRouteBinding.valid() && d.HTTPContract.Path != d.HTTPRouteBinding.Path &&
		identifier.MatchString(d.SQLite.Constant) && d.SQLite.Constant != "_" && identifier.MatchString(d.SQLite.Table) &&
		validPath(d.SQLite.Path, ".rs") && validDigest(d.SQLite.ContentSHA256)
}

func (f fileLocator) valid() bool {
	return validPath(f.Path, ".json") && validDigest(f.ContentSHA256)
}

func validDeleteSelector(v sourcealignedindex.ContractOperation) bool {
	if v.Method != "DELETE" || v.OperationID == "" || len(v.OperationID) > 128 ||
		v.Path == "" || len(v.Path) > 512 || v.Path[0] != '/' || strings.Contains(v.Path, "//") {
		return false
	}
	for i := 0; i < len(v.OperationID); i++ {
		if !operationIdentifierByte(v.OperationID[i]) {
			return false
		}
	}
	for _, part := range strings.Split(v.Path[1:], "/") {
		if part == "." || part == ".." {
			return false
		}
		for i := 0; i < len(part); i++ {
			if !operationIdentifierByte(part[i]) && part[i] != '~' {
				return false
			}
		}
	}
	return true
}

func operationIdentifierByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
		c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-'
}

func validPath(value, suffix string) bool {
	if len(value) > 16<<10 || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 4096 || !strings.HasSuffix(value, suffix) ||
		strings.Contains(value, "\\") || (len(value) >= 2 && value[1] == ':' &&
		(value[0] >= 'a' && value[0] <= 'z' || value[0] >= 'A' && value[0] <= 'Z')) {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) > 256 {
		return false
	}
	for _, component := range parts {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return !strings.ContainsFunc(value, func(ch rune) bool {
		return unicode.IsControl(ch) || ch == 0xfeff || ch == 0x061c || ch == 0x200e || ch == 0x200f ||
			ch >= 0x2028 && ch <= 0x202e || ch >= 0x2066 && ch <= 0x2069
	})
}
