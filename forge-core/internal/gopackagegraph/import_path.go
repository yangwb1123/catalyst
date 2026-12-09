package gopackagegraph

// IsCanonicalImportPath tests the existing lexical import spelling profile.
// It neither resolves the import nor selects a build or module dependency.
func IsCanonicalImportPath(value string) bool {
	return canonicalImportPath(value)
}
