package executionleaseregistry

import (
	"strings"
	"unicode/utf8"

	"forgeos/forge-core/internal/executionlease"
)

const maxLeaseIDBytes = 128 // mirrors the lease contract's frozen ID bound

// validDigest mirrors the lease contract's canonical digest check (64 lowercase
// hex). A local copy keeps this package from widening the lease API for a pure
// five-line predicate.
func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	return strings.Trim(value, "0123456789abcdef") == ""
}

// validateToken mirrors executionlease's fencing-token shape check for the same
// reason: the predicate is pure and its bound is a frozen wire limit.
func validateToken(value string) error {
	if !utf8.ValidString(value) || value == "" || len(value) > 256 ||
		strings.TrimSpace(value) != value || strings.ContainsAny(value, "\x00\r\n") {
		return executionlease.ErrInvalidFencingToken
	}
	return nil
}
