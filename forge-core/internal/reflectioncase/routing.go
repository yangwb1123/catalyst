package reflectioncase

import "fmt"

// RoutingChoice selects the destination of one declared proposal. The closed
// enum is not a procedure or capability authorization.
type RoutingChoice struct {
	Destination string `json:"destination"`
	FindingID   string `json:"finding_id"`
	OwnerRef    string `json:"owner_ref"`
}

// RoutingRequest binds routing to the immutable first-pass lock. Exactly one
// proposal descriptor per required finding is supported in this R0 profile.
type RoutingRequest struct {
	APIVersion       string          `json:"api_version"`
	Canonicalization string          `json:"canonicalization"`
	FirstPassSHA256  string          `json:"first_pass_sha256"`
	Routes           []RoutingChoice `json:"routes"`
}

type proposalDescriptor struct {
	CaseSHA256      string `json:"case_sha256"`
	Destination     string `json:"destination"`
	FindingID       string `json:"finding_id"`
	FirstPassSHA256 string `json:"first_pass_sha256"`
	OwnerRef        string `json:"owner_ref"`
}

type routingReceipt struct {
	Applied        bool               `json:"applied"`
	Disposition    string             `json:"disposition"`
	Proposal       proposalDescriptor `json:"proposal"`
	ProposalSHA256 string             `json:"proposal_sha256"`
	Reason         string             `json:"reason"`
	ReceiptSHA256  string             `json:"receipt_sha256"`
	TargetState    *string            `json:"target_state"`
}

// CanonicalRoutingRequestJSON encodes the exact bounded declared choices.
func CanonicalRoutingRequestJSON(value RoutingRequest) ([]byte, error) {
	if value.APIVersion != RouteAPI || value.Canonicalization != Canonicalization ||
		!digest(value.FirstPassSHA256) || value.Routes == nil || len(value.Routes) > maxFindings {
		return nil, fmt.Errorf("invalid reflection routing request profile or inventory")
	}
	for i, row := range value.Routes {
		if !validDestination(row.Destination) || !identifier(row.FindingID) || !identifier(row.OwnerRef) ||
			i > 0 && value.Routes[i-1].FindingID >= row.FindingID {
			return nil, fmt.Errorf("routing choices require supported destination and unique strictly ordered findings")
		}
	}
	return encode(value, maxRouteBytes)
}

func validDestination(value string) bool {
	switch value {
	case "claim", "debt", "eval", "rule", "adr", "new_work_intent":
		return true
	default:
		return false
	}
}

func prepareRouting(lock firstPass, raw []byte) ([]routingReceipt, error) {
	var route RoutingRequest
	if err := decodeExact(raw, &route, maxRouteBytes, CanonicalRoutingRequestJSON); err != nil {
		return nil, err
	}
	if route.FirstPassSHA256 != lock.FirstPassSHA256 || len(route.Routes) != len(lock.Findings) {
		return nil, fmt.Errorf("routing does not exactly cover the locked required findings")
	}
	receipts := make([]routingReceipt, 0, len(route.Routes))
	for i, item := range route.Routes {
		if !lock.Findings[i].Required || item.FindingID != lock.Findings[i].FindingID {
			return nil, fmt.Errorf("routing uses a foreign, missing, or non-required finding")
		}
		receipt, err := describeRoute(lock, item)
		if err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	return receipts, nil
}

func describeRoute(lock firstPass, item RoutingChoice) (routingReceipt, error) {
	proposal := proposalDescriptor{CaseSHA256: lock.Basis.CaseSHA256, Destination: item.Destination, FindingID: item.FindingID,
		FirstPassSHA256: lock.FirstPassSHA256, OwnerRef: item.OwnerRef}
	raw, err := encode(proposal, maxRouteBytes)
	if err != nil {
		return routingReceipt{}, err
	}
	receipt := routingReceipt{Disposition: "proposal_only_not_submitted", Proposal: proposal,
		ProposalSHA256: sealedDigest(domainProposal, raw), Reason: "selected_required_follow_up"}
	raw, err = encode(receipt, maxRouteBytes)
	if err != nil {
		return routingReceipt{}, err
	}
	receipt.ReceiptSHA256 = sealedDigest(domainReceipt, raw)
	return receipt, nil
}
