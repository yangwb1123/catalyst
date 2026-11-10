// Package owner owns the exact caller-declared placement owner value. Validation
// checks its wire shape only; it does not authenticate the declaration.
package owner

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Owner is an exact declared owner tuple; comparison never normalizes values.
type Owner struct {
	Issuer   string `json:"issuer"`
	Subject  string `json:"subject"`
	TenantID string `json:"tenant_id"`
}

// Valid preserves the placement declaration's bounded, non-normalizing checks.
func (value Owner) Valid() bool {
	return validPart(value.Issuer) && validPart(value.Subject) && validPart(value.TenantID)
}

func validPart(value string) bool {
	return utf8.ValidString(value) && value != "" && len(value) <= 512 &&
		strings.TrimSpace(value) == value && !strings.ContainsFunc(value, unicode.IsControl)
}
