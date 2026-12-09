package employeescenario

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"forgeos/forge-core/internal/authn"
)

const (
	runtimeTenant   = "synthetic-employee-tenant"
	runtimeActor    = "synthetic-operator"
	runtimeAudience = "synthetic-employee-runtime"
	runtimeKeyID    = "ephemeral-employee-test-key"
	runtimeJWKSPath = "/employee-fixture-jwks"
)

// employeeRuntimeAuthenticator exercises the real authn boundary using an
// ephemeral loopback issuer. Only public key material is served; the private
// key and bearer tokens remain in memory for this test.
func employeeRuntimeAuthenticator(t *testing.T) (*authn.Authenticator, func(subject, tenant, scope string) string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal("could not generate ephemeral employee fixture key")
	}
	t.Cleanup(func() { clear(private) })
	jwks, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "OKP", "crv": "Ed25519", "kid": runtimeKeyID, "use": "sig", "alg": "EdDSA",
		"x": base64.RawURLEncoding.EncodeToString(public),
	}}})
	if err != nil {
		t.Fatal("could not encode employee fixture public JWKS")
	}
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != runtimeJWKSPath || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwks)
	}))
	t.Cleanup(issuer.Close)
	endpoint := issuer.URL + runtimeJWKSPath
	client := *issuer.Client()
	client.Transport = employeeRuntimeJWKSTransport{endpoint: endpoint, loopback: client.Transport}
	auth, err := authn.New(authn.Config{
		Issuer: issuer.URL, Audience: runtimeAudience, JWKSURL: endpoint,
		ExpectedTenantID: runtimeTenant, ExpectedSubjectID: runtimeActor,
		JWKSHTTPClient: &client, JWKSMaxBytes: 4096, JWKSRefreshInterval: 24 * time.Hour,
	})
	if err != nil {
		t.Fatalf("initialize in-memory employee fixture authenticator: %v", err)
	}
	t.Cleanup(auth.Close)
	return auth, employeeRuntimeTokenSigner(t, issuer.URL, private)
}

type employeeRuntimeJWKSTransport struct {
	endpoint string
	loopback http.RoundTripper
}

func (transport employeeRuntimeJWKSTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.URL.String() != transport.endpoint {
		return nil, errors.New("employee fixture JWKS transport admits only its loopback endpoint")
	}
	return transport.loopback.RoundTrip(req)
}

func employeeRuntimeTokenSigner(t *testing.T, issuer string, private ed25519.PrivateKey) func(subject, tenant, scope string) string {
	t.Helper()
	encode := base64.RawURLEncoding.EncodeToString
	header, err := json.Marshal(map[string]string{"typ": "at+jwt", "alg": "EdDSA", "kid": runtimeKeyID})
	if err != nil {
		t.Fatal("could not encode employee fixture token header")
	}
	encodedHeader := encode(header)
	return func(subject, tenant, scope string) string {
		t.Helper()
		now := time.Now()
		claims, err := json.Marshal(map[string]any{
			"iss": issuer, "sub": subject, "aud": runtimeAudience, "tenant_id": tenant, "scope": scope,
			"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		})
		if err != nil {
			t.Fatal("could not encode employee fixture token claims")
		}
		input := encodedHeader + "." + encode(claims)
		signature := ed25519.Sign(private, []byte(input))
		return input + "." + encode(signature)
	}
}
