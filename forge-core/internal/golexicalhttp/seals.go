package golexicalhttp

import (
	"crypto/sha256"
	"encoding/hex"
)

const (
	composedCanonicalization = "forgeos.canonical-json/v1"
	composedViewDomain       = "forgeos.governance.go-lexical-http-composed-view.v1"
	overlayNodesDomain       = "forgeos.governance.go-lexical-http-overlay-node-set.v1"
	overlayEdgesDomain       = "forgeos.governance.go-lexical-http-overlay-edge-set.v1"
	overlayCoverageDomain    = "forgeos.governance.go-lexical-http-overlay-coverage.v1"
)

type sealItems[T any] struct {
	ItemCount int `json:"item_count"`
	Items     []T `json:"items"`
}

func sealComposite(view *CompositeView) error {
	var err error
	view.OverlayNodeSetSHA256, err = sealOverlaySet(overlayNodesDomain, view.OverlayNodes)
	if err != nil {
		return err
	}
	view.OverlayEdgeSetSHA256, err = sealOverlaySet(overlayEdgesDomain, view.OverlayEdges)
	if err != nil {
		return err
	}
	view.OverlayCoverageSHA256, err = sealOverlaySet(overlayCoverageDomain, view.OverlayCoverage)
	if err != nil {
		return err
	}
	view.Canonicalization = composedCanonicalization
	view.ViewSHA256 = ""
	view.ViewSHA256, err = composedWireDigest(composedViewDomain, *view)
	return err
}

func sealOverlaySet[T any](domain string, values []T) (string, error) {
	return composedWireDigest(domain, sealItems[T]{ItemCount: len(values), Items: values})
}

func composedWireDigest(domain string, value any) (string, error) {
	encoded, err := encodeComposite(value)
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	_, _ = digest.Write([]byte(domain))
	_, _ = digest.Write([]byte{0})
	_, _ = digest.Write(encoded)
	return hex.EncodeToString(digest.Sum(nil)), nil
}
