package deviceidentityproof

import "strings"

// validDigest mirrors the identity contract's canonical digest check (64 lowercase
// hex). A local copy avoids exporting another symbol from the identity value model.
func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	return strings.Trim(value, "0123456789abcdef") == ""
}
