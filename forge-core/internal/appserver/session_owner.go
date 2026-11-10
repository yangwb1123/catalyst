package appserver

import (
	"net/http"
	"strings"

	"forgeos/forge-core/internal/authn"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	"forgeos/forge-core/internal/runtimebridge/model"
)

// sessionOwner is the app-server's private authenticated HTTP owner binding.
// It is not a bridge DTO or a serialized contract. Only the Conversation/Run
// bridge boundary converts it to that protocol's owner representation.
type sessionOwner struct {
	Issuer   string
	Subject  string
	TenantID string
}

func authenticatedSessionOwner(r *http.Request) (sessionOwner, bool) {
	principal, ok := authn.PrincipalFromContext(r.Context())
	if !ok {
		return sessionOwner{}, false
	}
	owner := sessionOwner{Issuer: principal.Issuer, Subject: principal.Subject, TenantID: principal.TenantID}
	if strings.TrimSpace(owner.Issuer) == "" || len(owner.Issuer) > 2048 ||
		strings.TrimSpace(owner.Subject) == "" || len(owner.Subject) > 255 ||
		strings.TrimSpace(owner.TenantID) == "" || len(owner.TenantID) > 256 ||
		strings.ContainsAny(owner.Issuer+owner.Subject+owner.TenantID, "\x00\r\n") {
		return sessionOwner{}, false
	}
	return owner, true
}

func (owner sessionOwner) bridgeOwner() model.Owner {
	return model.Owner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}
}

func (owner sessionOwner) placementOwner() placementowner.Owner {
	return placementowner.Owner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}
}

func (owner sessionOwner) matchesPlacement(value placementowner.Owner) bool {
	return value == owner.placementOwner()
}
