package grantrequestsetcontract

const (
	canonicalization = "forgeos.canonical-json/v1"
	setAPI           = "forgeos.aadm.grant-request-set/v1"
	setKind          = "GrantRequestSet"
	setMode          = "authority_neutral_proposal_bound_preissuance_aggregation_only"
	setPrefix        = "grant-request-set-"

	proposalBindingState = "structurally_bound_unauthenticated"
	notEvaluated         = "not_evaluated"
	authorizationNone    = "none"
	issuanceNotPerformed = "not_performed"
	issuancePhase        = "plan_finalization"
	persistenceNone      = "none"

	maxEntries      = 64
	maxSetBytes     = 64 * 1024 * 1024
	maxClosureBytes = maxSetBytes
	maxActionBytes  = 2 * 1024 * 1024
	maxDepth        = 20
	maxObjectFields = 64
	maxArrayItems   = 256
	maxStringBytes  = 16 * 1024
	maxJSONNodes    = 1_000_000
	maxValidityMS   = 300_000
)

var setDomain = []byte("forgeos.aadm.grant-request-set.v1\x00")

const SuccessMarker = "STRUCTURALLY_VALID_GRANT_REQUEST_SET_V1"
