package proposalboundgrantrequestcontract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func resealRequestForTest(t *testing.T, value *Request, mutate func(*Request)) *Request {
	t.Helper()
	changed, err := cloneValue(value, maxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	changed.RequestID, changed.RequestSHA256 = "", ""
	mutate(changed)
	sealed, err := SealRequest(changed)
	if err != nil {
		t.Fatalf("mutated request did not remain locally valid: %v", err)
	}
	return sealed
}

func TestEveryProjectedRequestRelationRejectsDrift(t *testing.T) {
	value, _ := golden(t)
	request := &value.ProposalBoundGrantRequest
	zeroHash := strings.Repeat("0", 64)
	tests := []struct {
		name   string
		mutate func(*Request)
	}{
		{"proposal", func(v *Request) { v.ProposalRef = ProposalRef{"decision-transaction-" + zeroHash, zeroHash} }},
		{"action", func(v *Request) { v.RequestedActionSHA256 = zeroHash }},
		{"option", func(v *Request) { v.SelectedOptionID = "different-option" }},
		{"approval refs", func(v *Request) { v.ApprovalRefs[0].AuthorityDomain += ".drift" }},
		{"binding", func(v *Request) { v.Bindings.ContextSHA256 = zeroHash }},
		{"budget", func(v *Request) { v.Budget.MaxCalls++ }},
		{"capability", func(v *Request) { v.Capability.CapabilityID += ".drift" }},
		{"scope", func(v *Request) {
			v.Scope.Allow[0].Resources[0] = json.RawMessage(`{"match":"exact","path":"docs/OTHER.md","scope_kind":"repo_path"}`)
		}},
		{"separation", func(v *Request) { v.SeparationOfDuty.Requester.PrincipalID += "-drift" }},
		{"subject", func(v *Request) { v.Subject.PrincipalID += "-drift" }},
		{"task", func(v *Request) { v.TaskBinding.TaskID += "-drift" }},
		{"usage", func(v *Request) { v.UsagePolicy.ConsumptionMode = "single_use" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed := resealRequestForTest(t, request, test.mutate)
			if err := ValidateRequestRelations(&value.ATSProjectionClosure, changed); err == nil {
				t.Fatal("relation drift was accepted")
			}
		})
	}
}

func TestAuthorityPromotionAndAttestationsFailClosed(t *testing.T) {
	value, _ := golden(t)
	request := &value.ProposalBoundGrantRequest
	tests := []struct {
		name   string
		mutate func(*Request)
	}{
		{"requester authentication", func(v *Request) { v.RequesterAuthenticationState = "authenticated" }},
		{"grant authentication", func(v *Request) { v.GrantAuthenticationState = "authenticated" }},
		{"approval authentication", func(v *Request) { v.ApprovalAuthenticationState = "authenticated" }},
		{"authorization", func(v *Request) { v.AuthorizationDecision = "allow" }},
		{"attestation", func(v *Request) { v.Attestations.Authorization = true }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed, _ := cloneValue(request, maxRequestBytes)
			changed.RequestID, changed.RequestSHA256 = "", ""
			test.mutate(changed)
			if _, err := SealRequest(changed); err == nil {
				t.Fatal("authority promotion was accepted")
			}
		})
	}
}

func TestSelectedOptionIDUsesKernelIdentifierGrammar(t *testing.T) {
	value, _ := golden(t)
	request, _ := cloneValue(&value.ProposalBoundGrantRequest, maxRequestBytes)
	request.RequestID, request.RequestSHA256 = "", ""
	request.SelectedOptionID = "Bad Option"
	if _, err := SealRequest(request); err == nil {
		t.Fatal("schema-invalid selected_option_id was accepted")
	}
}

func TestDigestAPIsBlankOnlyTheirOwnIdentity(t *testing.T) {
	value, _ := golden(t)
	request := value.ProposalBoundGrantRequest
	request.RequestID, request.RequestSHA256 = "ignored", "ignored"
	digest, err := RequestDigest(&request)
	if err != nil || digest != value.ProposalBoundGrantRequest.RequestSHA256 {
		t.Fatalf("request digest = %s, %v", digest, err)
	}
	closure := *value
	closure.ClosureID, closure.ClosureSHA256 = "ignored", "ignored"
	digest, err = ClosureDigest(&closure)
	if err != nil || digest != value.ClosureSHA256 {
		t.Fatalf("closure digest = %s, %v", digest, err)
	}
}

func TestStrictRequestDecoderRejectsNonCanonicalOrInvalidWireJSON(t *testing.T) {
	value, _ := golden(t)
	raw, err := canonicalBytes(&value.ProposalBoundGrantRequest, maxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"leading whitespace":  append([]byte(" "), raw...),
		"trailing whitespace": append(append([]byte(nil), raw...), '\n'),
		"duplicate key":       append([]byte(`{"api_version":"duplicate",`), raw[1:]...),
		"unknown key":         append([]byte(`{"unexpected":true,`), raw[1:]...),
		"float": bytes.Replace(raw, []byte(`"requested_ttl_ms":3600000`),
			[]byte(`"requested_ttl_ms":3600000.0`), 1),
		"overflow": bytes.Replace(raw, []byte(`"requested_ttl_ms":3600000`),
			[]byte(`"requested_ttl_ms":9223372036854775808`), 1),
		"invalid utf8": append(append([]byte(nil), raw...), 0xff),
	}
	for name, candidate := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeRequest(candidate); err == nil {
				t.Fatal("invalid request encoding was accepted")
			}
		})
	}
}

func TestRequestDecoderEnforcesByteCeiling(t *testing.T) {
	oversized := bytes.Repeat([]byte(" "), maxRequestBytes+1)
	if _, err := DecodeRequest(oversized); err == nil {
		t.Fatal("oversized request was accepted")
	}
}

func TestStandaloneRequestRetainsFourMiBCeilingBeyondGrantEnvelopeLimit(t *testing.T) {
	value, _ := golden(t)
	request, err := cloneValue(&value.ProposalBoundGrantRequest, maxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	request.RequestID, request.RequestSHA256 = "", ""
	request.Scope.Allow = make([]ScopeClause, 8)
	for clause := range request.Scope.Allow {
		resources := make([]json.RawMessage, 32)
		for index := range resources {
			path := fmt.Sprintf("%02d/%02d-", clause, index) + strings.Repeat("a", 4040)
			resources[index], err = rawFrom(map[string]any{
				"match": "exact", "path": path, "scope_kind": "repo_path"}, maxRequestBytes)
			if err != nil {
				t.Fatal(err)
			}
		}
		request.Scope.Allow[clause] = ScopeClause{Resources: resources}
	}
	raw, err := canonicalBytes(request, maxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= 1024*1024 || len(raw) >= maxRequestBytes {
		t.Fatalf("test request size = %d, want between Grant and Request ceilings", len(raw))
	}
	sealed, err := SealRequest(request)
	if err != nil {
		t.Fatalf("valid standalone request over Grant ceiling was rejected: %v", err)
	}
	if err := ValidateRequest(sealed); err != nil {
		t.Fatal(err)
	}
}
