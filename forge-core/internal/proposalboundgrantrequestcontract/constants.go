package proposalboundgrantrequestcontract

const (
	canonicalization      = "forgeos.canonical-json/v1"
	requestAPI            = "forgeos.aadm.proposal-bound-grant-request/v1"
	requestKind           = "ProposalBoundGrantRequest"
	requestPrefix         = "proposal-bound-grant-request-"
	requestMode           = "authority_neutral_structural_proposal_binding_only"
	closureAPI            = "forgeos.aadm.proposal-bound-grant-request-closure/v1"
	closureKind           = "ProposalBoundGrantRequestClosure"
	closurePrefix         = "proposal-bound-grant-request-closure-"
	proposalBindingState  = "structurally_bound_unauthenticated"
	authenticationState   = "not_evaluated"
	authorizationDecision = "none"
	proposalArtifactKind  = "decision-transaction-proposal-v1"
	successMarker         = "STRUCTURALLY_VALID_PROPOSAL_BOUND_GRANT_REQUEST_V1"

	maxRequestBytes      = 4 * 1024 * 1024
	maxClosureBytes      = 48 * 1024 * 1024
	maxRequestValidityMS = int64(300_000)
	maxRequestedTTLMS    = int64(86_400_000)
	maxDepth             = 18
	maxObjectFields      = 64
	maxArrayItems        = 256
	maxStringBytes       = 16 * 1024
	maxJSONNodes         = 1_000_000
	maxApprovals         = 32
)

var (
	requestDomain          = []byte("forgeos.aadm.proposal-bound-grant-request.v1\x00")
	closureDomain          = []byte("forgeos.aadm.proposal-bound-grant-request-closure.v1\x00")
	grantEnvelopeDomain    = []byte("forgeos.aadm.proposal-bound-grant-request.grant-envelope.v1\x00")
	approvalEnvelopeDomain = []byte("forgeos.aadm.proposal-bound-grant-request.approval-envelope.v1\x00")
)
