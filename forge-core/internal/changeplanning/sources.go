package changeplanning

import (
	"bytes"
	"fmt"
	"unicode"
	"unicode/utf8"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	maxSources          = 128
	maxSourceBytes      = 1 << 20
	maxTotalSourceBytes = 8 << 20
	maxPathBytes        = 16 << 10
)

// SourceInput is one explicit whole file already supplied by the caller.
// The planner neither opens its path nor trusts a detached digest.
type SourceInput struct {
	Path    string
	Content []byte
}

// Witness binds proof references to a selected strict capture entry. It does
// not authenticate a document's claims or independently validate evidence.
type Witness struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
}

type capturedSource struct {
	proof Witness
	raw   []byte
}

func bindSources(entries []projectsnapshot.Entry, inputs []SourceInput) (map[string]capturedSource, []Witness, error) {
	if err := validateSources(inputs); err != nil {
		return nil, nil, err
	}
	manifest := make(map[string]projectsnapshot.Entry, len(entries))
	for _, entry := range entries {
		manifest[entry.Path] = entry
	}
	sources := make(map[string]capturedSource, len(inputs))
	proofs := make([]Witness, 0, len(inputs))
	for _, input := range inputs {
		entry, found := manifest[input.Path]
		if !found || entry.Kind != "regular" || entry.ContentSHA256 == nil || int64(len(input.Content)) != entry.Bytes {
			return nil, nil, fmt.Errorf("planning evidence is not the exact included regular capture entry")
		}
		owned := bytes.Clone(input.Content)
		sum := rawDigest(owned)
		if sum != *entry.ContentSHA256 {
			return nil, nil, fmt.Errorf("planning evidence bytes disagree with the captured digest")
		}
		proof := Witness{entry.Bytes, sum, entry.EntrySHA256, entry.Path, entry.PathSHA256}
		sources[input.Path] = capturedSource{proof: proof, raw: owned}
		proofs = append(proofs, proof)
	}
	return sources, proofs, nil
}

func validateSources(inputs []SourceInput) error {
	if len(inputs) == 0 || len(inputs) > maxSources {
		return fmt.Errorf("planning evidence source count outside bounds")
	}
	remaining := maxTotalSourceBytes
	for i, input := range inputs {
		if len(input.Path) == 0 || len(input.Path) > maxPathBytes ||
			i > 0 && inputs[i-1].Path >= input.Path ||
			len(input.Content) > maxSourceBytes || len(input.Content) > remaining {
			return fmt.Errorf("planning evidence paths must be unique and sorted, with bounded preimages")
		}
		remaining -= len(input.Content)
	}
	return nil
}

func safeText(value string, maxBytes int) bool {
	if len(value) == 0 || len(value) > maxBytes || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || r == utf8.RuneError || r == 0x061c || r == 0x200e || r == 0x200f ||
			r >= 0x2028 && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return false
		}
	}
	return true
}

func validLabel(s string) bool {
	if len(s) == 0 || len(s) > 160 {
		return false
	}
	for i, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			continue
		}
		if i == 0 || r != '.' && r != '_' && r != '-' && r != ':' {
			return false
		}
	}
	return true
}
