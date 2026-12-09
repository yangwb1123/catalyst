//go:build unix && !aix && !solaris

package adrdecisionheadauthority

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const storageHeadScope = "database-engine:checkout"
const storageHeadContext = "Transactions must preserve cross-order relational invariants.\n\nThis requirement is scoped to checkout storage."
const storageHeadConsequences = "Keep schema migrations in the release path.\n\nRevisit after independently validated changes to write patterns."
const storageHeadExpires = testObserved + 86_400_000

func storageHeadProposal(t *testing.T, fixture *authorityFixture, id, choice string, supersedes []string) string {
	t.Helper()
	return storageHeadProposalWithDrivers(t, fixture, id, choice, supersedes, []string{"driver:relational-integrity-v1"})
}

func storageHeadProposalWithDrivers(t *testing.T, fixture *authorityFixture, id, choice string, supersedes, drivers []string) string {
	t.Helper()
	name := id + "-synthetic-checkout-storage.md"
	fixture.retargetProposal(t, id, name, supersedes)
	frontmatter, _ := splitTestADR(t, fixture.proposal)
	frontmatter["scope_refs"] = []any{storageHeadScope, "database-option:" + strings.ToLower(choice)}
	frontmatter["decision_driver_claim_ids"] = stringsToAny(drivers)
	frontmatter["decision"] = "Use " + choice + " for checkout storage."
	frontmatter["title"] = "Synthetic checkout storage decision"
	frontmatter["expires_at_unix_ms"] = storageHeadExpires
	frontmatter["alternatives"] = storageHeadAlternatives(choice)
	body := fmt.Appendf(nil, "# %s: Synthetic checkout storage decision\n\n## Context\n%s\n\n"+
		"## Decision\nSelect %s.\n\n## Consequences\n%s\n\n"+
		"## Validation\nCheck the synthetic write invariants.\n\n## Limitations\nNo real migration was performed.\n",
		id, storageHeadContext, choice, storageHeadConsequences)
	frontmatter["body_sha256"] = adrDigest("forgeos.architecture-decision-record-body.v2", body)
	frontmatter["self_sha256"] = ""
	frontmatter["self_sha256"] = adrDigest("forgeos.architecture-decision-record.v2", canonicalForTest(t, frontmatter), body)
	fixture.proposal = bytes.Join([][]byte{[]byte("---\n"), canonicalForTest(t, frontmatter), []byte("\n---\n\n"), body}, nil)
	fixture.rebindProposal(t, id, name, frontmatter)
	return name
}

func storageHeadAlternatives(choice string) []any {
	postgres := map[string]any{"alternative_id": "postgresql", "description": "Keep relational PostgreSQL storage.",
		"disposition": "candidate", "rationale": "Relational invariants match the ongoing query requirements."}
	mongo := map[string]any{"alternative_id": "mongodb", "description": "Use a document data model in MongoDB.",
		"disposition": "rejected", "rationale": "A document model does not remove the need to enforce cross-order constraints."}
	if choice == "MongoDB" {
		postgres["disposition"], mongo["disposition"] = "rejected", "candidate"
		postgres["rationale"], mongo["rationale"] = "The new synthetic proposal favors document storage.", "The alternative has fresh validation."
	}
	return []any{mongo, postgres}
}
