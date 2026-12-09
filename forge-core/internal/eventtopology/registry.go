package eventtopology

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	registryAPI         = "forgeos.governance.explicit-event-topology/v1"
	maxRegistryBytes    = 64 << 10
	maxRegistryRoles    = 64
	maxRegistryPath     = 16 << 10
	maxRegistryIdentity = 128
)

// Endpoint selects an exact operation in one independently captured
// application declaration. It does not identify a runtime process.
type Endpoint struct {
	ApplicationID string `json:"application_id"`
	OperationID   string `json:"operation_id"`
	Path          string `json:"path"`
}

type registryReceiver struct {
	Endpoint Endpoint `json:"endpoint"`
	Role     string   `json:"role"`
}

type registryDocument struct {
	APIVersion  string             `json:"api_version"`
	EventName   string             `json:"event_name"`
	Receivers   []registryReceiver `json:"receivers"`
	Sender      Endpoint           `json:"sender"`
	TransportID string             `json:"transport_id"`
}

type registryEvidence struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EndByte       int    `json:"end_byte"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
	StartByte     int    `json:"start_byte"`
}

// bindRegistry consumes a strictly validated ADR-0070 envelope. Registry
// bytes declare proposed connections, not transport execution or authority.
func bindRegistry(envelope projectsnapshot.Envelope, path string, raw []byte) (*registryDocument, *registryEvidence, error) {
	if path == "" && len(raw) == 0 {
		return nil, nil, nil
	}
	if !validRegistryPath(path) || len(raw) > maxRegistryBytes {
		return nil, nil, fmt.Errorf("explicit event registry selection is outside bounds")
	}
	entry, err := exactRegistryEntry(envelope.Snapshot.SourceManifest.Entries, path)
	if err != nil {
		return nil, nil, err
	}
	if len(raw) == 0 && (entry == nil || entry.Kind == "tracked_absent") {
		return nil, nil, nil
	}
	if len(raw) == 0 || entry == nil || entry.Kind != "regular" ||
		entry.Bytes != int64(len(raw)) || entry.ContentSHA256 == nil ||
		*entry.ContentSHA256 != registryRawDigest(raw) {
		return nil, nil, fmt.Errorf("explicit event registry does not match exact regular capture entry")
	}
	document, err := decodeRegistry(raw)
	if err != nil {
		return nil, nil, err
	}
	return document, &registryEvidence{
		Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EndByte: len(raw),
		EntrySHA256: entry.EntrySHA256, Path: entry.Path, PathSHA256: entry.PathSHA256,
	}, nil
}

func exactRegistryEntry(entries []projectsnapshot.Entry, path string) (*projectsnapshot.Entry, error) {
	var match *projectsnapshot.Entry
	for i := range entries {
		if entries[i].Path != path {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("explicit event registry path has ambiguous capture entries")
		}
		match = &entries[i]
	}
	return match, nil
}

func decodeRegistry(raw []byte) (*registryDocument, error) {
	var document registryDocument
	if len(raw) == 0 || len(raw) > maxRegistryBytes || json.Unmarshal(raw, &document) != nil {
		return nil, fmt.Errorf("invalid explicit event registry JSON")
	}
	canonical, err := json.Marshal(document)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, fmt.Errorf("explicit event registry requires exact canonical JSON")
	}
	if document.APIVersion != registryAPI || !registryIdentifier(document.EventName, maxRegistryIdentity) ||
		!validTransportID(document.TransportID) || !validEndpoint(document.Sender) ||
		document.Receivers == nil || len(document.Receivers) > maxRegistryRoles {
		return nil, fmt.Errorf("unsupported explicit event registry profile")
	}
	if err := validateRegistryReceivers(document); err != nil {
		return nil, err
	}
	return &document, nil
}

func validateRegistryReceivers(document registryDocument) error {
	seen := map[Endpoint]bool{document.Sender: true}
	previousRole := ""
	for _, receiver := range document.Receivers {
		if !validRole(receiver.Role) || receiver.Role <= previousRole ||
			!validEndpoint(receiver.Endpoint) || seen[receiver.Endpoint] {
			return fmt.Errorf("explicit event registry receivers are ambiguous or unsupported")
		}
		seen[receiver.Endpoint], previousRole = true, receiver.Role
	}
	return nil
}

func validEndpoint(endpoint Endpoint) bool {
	return validRegistryURN(endpoint.ApplicationID) &&
		registryIdentifier(endpoint.OperationID, maxRegistryIdentity) && validRegistryPath(endpoint.Path)
}

func validRole(value string) bool {
	return lowerRegistryLabel(value, 64)
}

func validTransportID(value string) bool {
	return lowerRegistryLabel(value, maxRegistryIdentity)
}

func lowerRegistryLabel(value string, maxBytes int) bool {
	if len(value) == 0 || len(value) > maxBytes || !isLowerASCII(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		char := value[i]
		if !isLowerASCII(char) && !isRegistryDigit(char) && char != '_' && char != '-' {
			return false
		}
	}
	return true
}

func validRegistryURN(value string) bool {
	if len(value) > 2*maxRegistryIdentity || !strings.HasPrefix(value, "urn:") {
		return false
	}
	namespace, identifier, found := strings.Cut(value[4:], ":")
	if !found || len(namespace) < 2 || len(namespace) > 32 {
		return false
	}
	for i := 0; i < len(namespace); i++ {
		char := namespace[i]
		if !isLowerASCII(char) && !isRegistryDigit(char) && (char != '-' || i == 0 || i == len(namespace)-1) {
			return false
		}
	}
	for _, component := range strings.Split(identifier, ":") {
		if !registryIdentifier(component, 2*maxRegistryIdentity) {
			return false
		}
	}
	return true
}

func validRegistryPath(value string) bool {
	if len(value) == 0 || len(value) > maxRegistryPath {
		return false
	}
	for _, component := range strings.Split(value, "/") {
		if component == "." || component == ".." || !registryToken(component, 255) {
			return false
		}
	}
	return true
}

func registryIdentifier(value string, maxBytes int) bool {
	return value != "." && value != ".." && registryToken(value, maxBytes)
}

func registryToken(value string, maxBytes int) bool {
	if len(value) == 0 || len(value) > maxBytes {
		return false
	}
	for i := 0; i < len(value); i++ {
		char := value[i]
		if !isRegistryAlnum(char) && char != '_' && char != '-' && char != '.' {
			return false
		}
	}
	return true
}

func isRegistryAlnum(char byte) bool {
	return isLowerASCII(char) || char >= 'A' && char <= 'Z' || isRegistryDigit(char)
}

func isLowerASCII(char byte) bool { return char >= 'a' && char <= 'z' }

func isRegistryDigit(char byte) bool { return char >= '0' && char <= '9' }

func registryRawDigest(raw []byte) string {
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
