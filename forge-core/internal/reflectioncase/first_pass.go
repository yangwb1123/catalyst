package reflectioncase

import "sort"

type preimageIdentity struct {
	EvidenceID    string `json:"evidence_id"`
	RequestSHA256 string `json:"request_sha256"`
}

type lockBasis struct {
	CaseSHA256           string             `json:"case_sha256"`
	CommandWitnesses     []preimageIdentity `json:"command_witnesses"`
	ContextPackageSHA256 string             `json:"context_package_sha256"`
	ContextRequestSHA256 string             `json:"context_request_sha256"`
	RecordsSHA256        string             `json:"records_sha256"`
}

type firstPass struct {
	APIVersion        string              `json:"api_version"`
	AssumptionAudit   []assumptionAudit   `json:"assumption_audit"`
	Authorization     string              `json:"authorization"`
	Basis             lockBasis           `json:"basis"`
	Canonicalization  string              `json:"canonicalization"`
	CaseID            string              `json:"case_id"`
	EvidenceAuthority string              `json:"evidence_authority"`
	Findings          []Finding           `json:"findings"`
	FirstPassSHA256   string              `json:"first_pass_sha256"`
	Profile           string              `json:"profile"`
	Status            string              `json:"status"`
	VerificationAudit []verificationAudit `json:"verification_audit"`
}

// LockFirstPass structurally reassembles the exact native ContextPackage,
// checks the native record set, then fixes the required findings before any
// routing choice or Executor rationale can be supplied to the second pass.
func LockFirstPass(input FirstPassInput) ([]byte, error) {
	out, err := deriveFirstPass(input)
	if err != nil {
		return nil, err
	}
	return encode(out, maxResultBytes)
}

func deriveFirstPass(input FirstPassInput) (firstPass, error) {
	native, err := bindInputs(input)
	if err != nil {
		return firstPass{}, err
	}
	out := firstPass{APIVersion: LockAPI, AssumptionAudit: []assumptionAudit{}, Authorization: "none",
		Basis: firstPassBasis(input), Canonicalization: Canonicalization, CaseID: native.caseValue.CaseID,
		EvidenceAuthority: "not_authenticated", Findings: []Finding{}, Profile: "r0_scoped_declared_assumptions_and_verifications",
		Status: "follow_up_required_no_clearance_claim", VerificationAudit: []verificationAudit{}}
	basis, err := encode(out.Basis, maxCaseBytes)
	if err != nil {
		return firstPass{}, err
	}
	if err := inspectInputs(&out, native, rawDigest(basis)); err != nil {
		return firstPass{}, err
	}
	raw, err := encode(out, maxResultBytes-64)
	if err != nil {
		return firstPass{}, err
	}
	out.FirstPassSHA256 = sealedDigest(domainFirst, raw)
	return out, nil
}

func firstPassBasis(input FirstPassInput) lockBasis {
	witnesses := make([]preimageIdentity, 0, len(input.CommandWitnesses))
	for _, command := range input.CommandWitnesses {
		witnesses = append(witnesses, preimageIdentity{EvidenceID: command.EvidenceID, RequestSHA256: rawDigest(command.RequestJSON)})
	}
	return lockBasis{
		CaseSHA256: sealedDigest(domainCase, input.CaseJSON), CommandWitnesses: witnesses,
		ContextPackageSHA256: rawDigest(input.ContextPackageJSON), ContextRequestSHA256: rawDigest(input.ContextRequestJSON),
		RecordsSHA256: rawDigest(input.RecordsJSON),
	}
}

func inspectInputs(out *firstPass, native acceptedInputs, basisSHA256 string) error {
	for _, assumption := range native.caseValue.Assumptions {
		row, kind, err := inspectAssumption(assumption, native)
		if err != nil {
			return err
		}
		out.AssumptionAudit = append(out.AssumptionAudit, row)
		out.Findings = append(out.Findings, makeFinding(basisSHA256, "assumption", assumption.RecordID, kind, assumption.UsedAsGuard))
	}
	for _, check := range native.caseValue.RequiredVerifications {
		row, kind, err := inspectVerification(check, native)
		if err != nil {
			return err
		}
		out.VerificationAudit = append(out.VerificationAudit, row)
		out.Findings = append(out.Findings, makeFinding(basisSHA256, "verification", check.CheckID, kind, kind == "declared_nonzero_exit"))
	}
	sort.Slice(out.Findings, func(i, j int) bool { return out.Findings[i].FindingID < out.Findings[j].FindingID })
	return nil
}

func makeFinding(basisSHA256, class, entity, kind string, blocker bool) Finding {
	severity := "MAJOR"
	if blocker {
		severity = "BLOCKER"
	}
	preimage := []byte(basisSHA256 + "\x00" + class + "\x00" + entity + "\x00" + kind)
	return Finding{DomainRisk: "unknown", EntityID: entity, FindingID: "finding-" + sealedDigest(domainFinding, preimage),
		Kind: kind, Required: true, Severity: severity}
}
