package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	bindingAPI         = "forgeos.governance.declared-openapi-go-association/v1"
	maxBindingBytes    = 32 << 10
	maxOperationIDLen  = 128
	maxContractPathLen = 512
)

// ContractOperation identifies an exact operation in a separately selected
// OpenAPI artifact. The path and method alone cannot establish a binding.
type ContractOperation struct {
	Method      string `json:"method"`
	OperationID string `json:"operation_id"`
	Path        string `json:"path"`
}

type declaredBinding struct {
	APIVersion       string              `json:"api_version"`
	ContractPath     string              `json:"contract_path"`
	ContractSelector ContractOperation   `json:"contract_selector"`
	GoSelector       golexicalhttp.Query `json:"go_selector"`
}

type bindingProof struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EndByte       int    `json:"end_byte"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
	StartByte     int    `json:"start_byte"`
}

// bindRouteDeclaration consumes entries from the exact validated ADR-0070
// envelope. An unselected/unobserved source supplies no binding; an invalid
// claimed preimage is an error. A binding declares intent, not conformance.
func bindRouteDeclaration(entries []projectsnapshot.Entry, path string, raw []byte) (declaredBinding, *bindingProof, error) {
	if path == "" && len(raw) == 0 {
		return declaredBinding{}, nil, nil
	}
	if !validBindingPath(path) || len(raw) > maxBindingBytes {
		return declaredBinding{}, nil, fmt.Errorf("association source path or bytes outside declaration bounds")
	}
	entry, err := exactBindingEntry(entries, path)
	if err != nil {
		return declaredBinding{}, nil, err
	}
	if len(raw) == 0 && (entry == nil || entry.Kind == "tracked_absent") {
		return declaredBinding{}, nil, nil
	}
	if len(raw) == 0 || entry == nil {
		return declaredBinding{}, nil, fmt.Errorf("association source requires an exact captured preimage")
	}
	captured, err := bindPreimage(*entry, selectedFile{content: raw, profile: bindingAPI})
	if err != nil {
		return declaredBinding{}, nil, err
	}
	declaration, err := decodeRouteDeclaration(raw)
	if err != nil {
		return declaredBinding{}, nil, err
	}
	return declaration, &bindingProof{
		Bytes: captured.Bytes, ContentSHA256: captured.ContentSHA256, EndByte: len(raw),
		EntrySHA256: captured.EntrySHA256, Path: captured.Path, PathSHA256: captured.PathSHA256,
	}, nil
}

func exactBindingEntry(entries []projectsnapshot.Entry, path string) (*projectsnapshot.Entry, error) {
	var match *projectsnapshot.Entry
	for i := range entries {
		if entries[i].Path != path {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("association path has ambiguous capture entries")
		}
		match = &entries[i]
	}
	return match, nil
}

func decodeRouteDeclaration(raw []byte) (declaredBinding, error) {
	var declaration declaredBinding
	if err := json.Unmarshal(raw, &declaration); err != nil {
		return declaredBinding{}, fmt.Errorf("invalid explicit association JSON")
	}
	exact, err := encodeCanonicalWire(declaration)
	if err != nil || !bytes.Equal(raw, exact) {
		return declaredBinding{}, fmt.Errorf("association must be one exact canonical declaration")
	}
	if declaration.APIVersion != bindingAPI || !validBindingPath(declaration.ContractPath) ||
		!validContractOperation(declaration.ContractSelector) {
		return declaredBinding{}, fmt.Errorf("unsupported association version, contract source or selector")
	}
	// Only the selector grammar is used here. The enclosing index pins the
	// actual project's authority-neutral identity.
	if golexicalhttp.ValidateSelection("association", &declaration.GoSelector) != nil ||
		declaration.ContractSelector.Method != declaration.GoSelector.Method ||
		declaration.ContractSelector.Path != declaration.GoSelector.MuxPattern {
		return declaredBinding{}, fmt.Errorf("association requires one exact shared literal method and path")
	}
	return declaration, nil
}

func validContractOperation(selector ContractOperation) bool {
	switch selector.Method {
	case "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "TRACE":
	default:
		return false
	}
	if len(selector.OperationID) > maxOperationIDLen || !bindingIdentifier(selector.OperationID) ||
		len(selector.Path) > maxContractPathLen || !strings.HasPrefix(selector.Path, "/") ||
		strings.Contains(selector.Path, "//") {
		return false
	}
	for _, part := range strings.Split(selector.Path[1:], "/") {
		if part == "." || part == ".." {
			return false
		}
		for i := 0; i < len(part); i++ {
			if !bindingIdentifierByte(part[i]) && part[i] != '~' {
				return false
			}
		}
	}
	return true
}

func validBindingPath(path string) bool {
	if !validPathLength(path) {
		return false
	}
	for _, component := range strings.Split(path, "/") {
		if component == "." || component == ".." || !bindingIdentifier(component) {
			return false
		}
	}
	return true
}

func bindingIdentifier(value string) bool {
	for i := 0; i < len(value); i++ {
		if !bindingIdentifierByte(value[i]) {
			return false
		}
	}
	return value != ""
}

func bindingIdentifierByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
		c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-'
}
