package adrdecisionheadauthority

import (
	"encoding/base64"
	"fmt"
	"strings"

	"forgeos/forge-core/internal/adrv2"
)

func acceptedHeadDocument(ledger map[string]any, admission AcceptedDecision) (*adrv2.Document, error) {
	request, err := acceptedHeadRequest(ledger, admission)
	if err != nil {
		return nil, err
	}
	encoded, err := stringField(request, "proposal_document_base64url")
	if err != nil || len(encoded) > base64.RawURLEncoding.EncodedLen(adrv2.MaxDocumentBytes) {
		return nil, fmt.Errorf("Accepted head has no bounded immutable proposal")
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != encoded ||
		!constantTimeEqual(sha256Bytes(raw), admission.SourcePhysicalSHA256) {
		return nil, fmt.Errorf("Accepted head proposal does not match its physical source identity")
	}
	document, err := adrv2.ValidateDocument(admission.DocumentName, raw)
	if err != nil {
		return nil, fmt.Errorf("Accepted head proposal is not an exact Proposed v2 document")
	}
	meta := document.Frontmatter
	if meta.Status != "proposed" || meta.ADRID != admission.ADRID || meta.DocumentName != admission.DocumentName ||
		!constantTimeEqual(meta.BodySHA256, admission.SourceBodySHA256) ||
		!constantTimeEqual(meta.SelfSHA256, admission.SourceSelfSHA256) ||
		!sameExpiry(meta.ExpiresAtUnixMS, admission.ExpiresAtUnixMS) {
		return nil, fmt.Errorf("Accepted head proposal does not match its document or expiry identity")
	}
	return document, nil
}

func acceptedHeadRequest(ledger map[string]any, admission AcceptedDecision) (map[string]any, error) {
	entries, err := arrayField(ledger, "entries")
	if err != nil {
		return nil, err
	}
	for _, raw := range entries {
		entry, err := objectValue(raw, "authenticated lifecycle entry")
		if err != nil {
			return nil, err
		}
		receipt, err := objectField(entry, "acceptance_receipt")
		if err != nil {
			return nil, err
		}
		if receipt["acceptance_id"] != admission.AcceptanceID {
			continue
		}
		return matchHeadRequest(entry, receipt, admission)
	}
	return nil, fmt.Errorf("Accepted head has no matching admission in its observed ledger")
}

func matchHeadRequest(entry, receipt map[string]any, admission AcceptedDecision) (map[string]any, error) {
	request, err := objectField(entry, "request")
	if err != nil {
		return nil, err
	}
	sequence, err := intField(entry, "sequence")
	if err != nil {
		return nil, err
	}
	requestDigest, err := stringField(request, "request_sha256")
	if err != nil {
		return nil, err
	}
	acceptedAt, err := intField(receipt, "accepted_at_unix_ms")
	if err != nil {
		return nil, err
	}
	receiptSequence, err := intField(receipt, "ledger_sequence")
	if err != nil {
		return nil, err
	}
	if receipt["adr_id"] != admission.ADRID || receipt["acceptance_sha256"] != admission.AcceptanceSHA256 ||
		receipt["proposal_binding_sha256"] != admission.ProposalBindingSHA256 ||
		acceptedAt != admission.AcceptedAtUnixMS || receiptSequence != sequence ||
		receipt["request_sha256"] != requestDigest {
		return nil, fmt.Errorf("Accepted head admission does not match its exact receipt and request")
	}
	if err := matchHeadProposalBinding(request, admission); err != nil {
		return nil, err
	}
	return request, nil
}

func matchHeadProposalBinding(request map[string]any, admission AcceptedDecision) error {
	prerequisite, err := objectField(request, "acceptance_prerequisite")
	if err != nil {
		return err
	}
	binding, err := objectField(prerequisite, "proposal_binding")
	if err != nil {
		return err
	}
	if binding["adr_id"] != admission.ADRID || binding["document_name"] != admission.DocumentName ||
		binding["physical_sha256"] != admission.SourcePhysicalSHA256 ||
		binding["body_sha256"] != admission.SourceBodySHA256 || binding["self_sha256"] != admission.SourceSelfSHA256 ||
		binding["proposal_binding_sha256"] != admission.ProposalBindingSHA256 {
		return fmt.Errorf("Accepted head does not match its admitted proposal binding")
	}
	return nil
}

func sameExpiry(left, right *int64) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

type decisionNarrative struct {
	context, decision, consequences string
}

// Called only after adrv2 validated its exact headings, spacing, and order.
func decodeDecisionNarrative(body []byte) (decisionNarrative, error) {
	_, content, found := strings.Cut(string(body), "\n\n## Context\n")
	context, content, decisionFound := strings.Cut(content, "\n\n## Decision\n")
	decision, content, consequencesFound := strings.Cut(content, "\n\n## Consequences\n")
	consequences, _, validationFound := strings.Cut(content, "\n\n## Validation\n")
	if !found || !decisionFound || !consequencesFound || !validationFound {
		return decisionNarrative{}, fmt.Errorf("Accepted head lacks immutable structured narrative")
	}
	return decisionNarrative{context: context, decision: decision, consequences: consequences}, nil
}
