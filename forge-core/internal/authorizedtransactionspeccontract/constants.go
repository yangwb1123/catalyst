package authorizedtransactionspeccontract

const (
	canonicalization      = "forgeos.canonical-json/v1"
	projectionAPI         = "forgeos.aadm.authorized-transaction-spec-unsigned-projection/v1"
	projectionKind        = "AuthorizedTransactionSpecUnsignedProjection"
	projectionMode        = "unsigned_pre_signing_structural_projection_only"
	proposalBindingState  = "unavailable_in_upstream_v1"
	closureAPI            = "forgeos.aadm.authorized-transaction-spec-projection-closure/v1"
	closureKind           = "AuthorizedTransactionSpecProjectionClosure"
	closurePrefix         = "authorized-transaction-spec-projection-closure-"
	policyState           = "not_evaluated"
	authorizationDecision = "none"

	maxProjectionBytes      = 2 * 1024 * 1024
	maxRequestedActionBytes = 2 * 1024 * 1024
	maxClosureBytes         = 40 * 1024 * 1024
	maxDepth                = 18
	maxObjectFields         = 64
	maxArrayItems           = 256
	maxStringBytes          = 16 * 1024
	maxApprovals            = 32
)

var (
	projectionDomain = []byte("forgeos.aadm.authorized-transaction-spec-unsigned-projection.v1\x00")
	closureDomain    = []byte("forgeos.aadm.authorized-transaction-spec-projection-closure.v1\x00")
)

const successMarker = "STRUCTURALLY_VALID_UNSIGNED_AUTHORIZED_TRANSACTION_SPEC_PROJECTION_V1"
