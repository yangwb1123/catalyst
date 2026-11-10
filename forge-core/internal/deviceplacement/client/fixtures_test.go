package client

import (
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
)

// Existing fixture builders retained locally after the capability split.

func validOwnerTuple() placementowner.Owner {
	return placementowner.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
}
