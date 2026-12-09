package gopackagegraph

// SelectedGoFileCount counts all selected regular Go files, including files
// that exceed the per-file parser limit and therefore have no readable path
// in GoFilePaths. It establishes neither build selection nor coverage.
func (plan *Plan) SelectedGoFileCount() int {
	if plan == nil {
		return 0
	}
	return len(plan.selected)
}
