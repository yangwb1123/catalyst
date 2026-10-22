package appserver

import (
	"context"
	"crypto/sha256"
	"fmt"
	"forgeos/forge-core/internal/executionprofile"
	intentmodel "forgeos/forge-core/internal/runtimebridge/intentmodel"
	"github.com/yangwb1123/snaplink/domains/authenticators"
	"github.com/yangwb1123/snaplink/infrastructure/defaultimpl"
	"github.com/yangwb1123/snaplink/interfaces/sso"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func waitForTUIOutput(t *testing.T, output *synchronizedCLIOutput, marker string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(output.String(), marker) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("live Snaplink JWT Rust TUI did not reach marker %q: %q", marker, output.String())
}

func snaplinkExecutionProfile(t *testing.T, projectID string) (*executionprofile.Catalog, intentmodel.ServerExecutionProfile) {
	t.Helper()
	profile := intentmodel.ServerExecutionProfile{
		ID: "profile-snaplink-inert-v1", SHA256: sha256.Sum256([]byte("snaplink-inert-execution-profile-v1")),
	}
	catalog, err := executionprofile.New([]executionprofile.Binding{{ProjectID: projectID, Profile: profile}})
	if err != nil {
		t.Fatal(err)
	}
	return catalog, profile
}

func startSnaplinkForgeTestIssuer(t *testing.T) (string, *http.Client, string, string, func()) {
	t.Helper()
	ctx := context.Background()
	ssoHTTP := httptest.NewUnstartedServer(nil)
	issuer := "https://" + ssoHTTP.Listener.Addr().String()
	users := defaultimpl.NewMemoryUserProvider()
	if err := users.CreateOrUpdate(ctx, &sso.User{ID: snaplinkForgeTestUser, Name: "Forge Snaplink Test User"}); err != nil {
		t.Fatal(err)
	}
	clients := defaultimpl.NewMemoryClientStore()
	forgeScopes := []string{"openid", "profile", "forge:conversations:read", "forge:conversations:write", deviceInventoryReadCandidateScope, devicePlacementRegistryCandidateScope, lifecycleRegistryCandidateReadScope, schedulerSelectionLeaseScope}
	for _, clientID := range []string{"forge-console", "forge-cli"} {
		clients.AddSeed(&sso.Client{
			ID: clientID, Name: clientID, TenantID: snaplinkForgeTestTenant, SubjectType: "public",
			AllowedScopes: forgeScopes, AllowedResources: []string{snaplinkForgeTestAudience},
			AllowedAuthenticators: []string{"password"}, TokenStrategy: "jwt", Active: true,
			TokenEndpointAuthMethod: "none", SkipConsent: true,
		})
	}
	password := authenticators.NewPasswordAuthenticator(authenticators.PasswordVerifierFunc(
		func(_ context.Context, username, supplied string) (*sso.AuthResult, error) {
			if username != snaplinkForgeTestUser || supplied != snaplinkForgeTestPassword {
				return nil, fmt.Errorf("bad credentials")
			}
			return &sso.AuthResult{UserID: snaplinkForgeTestUser}, nil
		},
	))
	issuerImpl := defaultimpl.NewEd25519JWTIssuer(
		defaultimpl.WithEd25519Issuer(issuer), defaultimpl.WithEd25519TokenTTL(5*time.Minute),
	)
	snaplink := sso.NewServer(
		sso.WithIssuer(issuer), sso.WithUserProvider(users),
		sso.WithSessionManager(defaultimpl.NewMemorySessionManager()), sso.WithClientStore(clients),
		sso.WithAuthenticator(password), sso.WithTokenIssuer("jwt", issuerImpl),
		sso.WithDefaultTokenStrategy("jwt"),
	)
	ssoHTTP.Config.Handler = snaplink.Handler()
	ssoHTTP.StartTLS()
	client := ssoHTTP.Client()
	tokenA := snaplinkForgeLogin(t, client, issuer, "forge-console")
	tokenB := snaplinkForgeLogin(t, client, issuer, "forge-cli")
	if tokenA == tokenB {
		t.Fatal("independent Snaplink clients returned identical access tokens")
	}
	return issuer, client, tokenA, tokenB, ssoHTTP.Close
}
