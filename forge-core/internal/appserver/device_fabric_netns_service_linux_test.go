//go:build linux && !android

package appserver

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
)

const (
	fabricProofIssuer = "https://127.0.0.1"
	fabricProofKeyID  = "fabric-proof-test-key"
)

type fabricProofFixture struct {
	root       string
	owner      deviceidentity.Owner
	identity   conversationTestIdentity
	jwks       []byte
	before     []byte
	beforeInfo os.FileInfo
}

func newFabricProofFixture(t *testing.T) fabricProofFixture {
	t.Helper()
	root := privateTestParent(t)
	for _, dir := range []string{"runtime-state", "fabric", ".ssh"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "runtime-fixture"), []byte("not a runtime executable\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".ssh", "config"), []byte("# private observer sentinel\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwks, err := json.Marshal(map[string]any{"keys": []any{map[string]string{
		"kty": "OKP", "crv": "Ed25519", "kid": fabricProofKeyID, "use": "sig", "alg": "EdDSA",
		"x": base64.RawURLEncoding.EncodeToString(pub),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	owner := deviceidentity.Owner{Issuer: fabricProofIssuer, Subject: "account-42", TenantID: "tenant-slate"}
	registry := fabricProofRegistry(root)
	writeLifecycleRegistrySourceFileAtPath(t, registry, owner, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{
		lifecycleRegistrySourceState(t, owner, "device-a", "runner-a", 1),
	})
	before, beforeInfo := readFabricProofRegistry(t, registry)
	return fabricProofFixture{root, owner, conversationTestIdentity{key: key, keyID: fabricProofKeyID, issuer: fabricProofIssuer}, jwks, before, beforeInfo}
}

func fabricProofRegistry(root string) string {
	return filepath.Join(root, "fabric", "lifecycle-registry.json")
}

func readFabricProofRegistry(t *testing.T, path string) ([]byte, os.FileInfo) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatal("proof fixture registry is not a private regular file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw, info
}

func (fixture fabricProofFixture) assertUnchanged(t *testing.T) {
	t.Helper()
	registry := fabricProofRegistry(fixture.root)
	raw, info := readFabricProofRegistry(t, registry)
	if !bytes.Equal(raw, fixture.before) || !os.SameFile(info, fixture.beforeInfo) {
		t.Fatal("test registry identity or bytes changed")
	}
	entries, err := os.ReadDir(filepath.Dir(registry))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(registry) {
		t.Fatalf("test registry directory inventory changed: %v", err)
	}
}

type fabricProofMemoryJWKS string

func (j fabricProofMemoryJWKS) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.URL.String() != fabricProofIssuer+"/jwks" {
		return nil, fmt.Errorf("unexpected request to in-memory key source")
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(string(j))), Request: r}, nil
}

func fabricProofServiceConfig(t *testing.T, root, mode, jwks string) Config {
	t.Helper()
	config := Config{
		ListenAddress: "127.0.0.1:0", StateDir: filepath.Join(root, "app-state"),
		Build: BuildInfo{Version: "fabric-proof"}, RuntimeExecutable: filepath.Join(root, "runtime-fixture"),
		RuntimeStateDir: filepath.Join(root, "runtime-state"),
		SnaplinkIssuer:  fabricProofIssuer, SnaplinkAudience: "forge-api", SnaplinkJWKSURL: fabricProofIssuer + "/jwks",
		ExpectedTenantID: "tenant-slate", ExpectedSubjectID: "account-42",
		JWKSHTTPClient:      &http.Client{Transport: fabricProofMemoryJWKS(jwks)},
		JWKSRefreshInterval: 24 * time.Hour,
	}
	switch mode {
	case "nil":
	case "off":
		config.DeviceFabricActivation = ptrDeviceFabricRequest(devicefabricgate.Request{Mode: devicefabricgate.ModeOff})
	case "inventory":
		activation := acceptedInventoryActivation()
		decision := devicefabricgate.Evaluate(activation)
		if !decision.Allowed || decision.Mode != devicefabricgate.ModeInventory {
			t.Fatal("synthetic INVENTORY fixture not accepted by the activation evaluator")
		}
		config.DeviceFabricActivation = ptrDeviceFabricRequest(activation)
		config.DeviceInventoryLifecycleRegistryFile = fabricProofRegistry(root)
	default:
		t.Fatal("unknown detached proof mode")
	}
	return config
}

func runFabricProofTracee(t *testing.T) {
	root := os.Getenv(fabricProofRoot)
	cwd, err := os.Getwd()
	if err != nil || !filepath.IsAbs(root) || cwd != root {
		t.Fatal("detached tracee requires its private working directory")
	}
	switch os.Getenv(fabricProofRole) {
	case "control":
		runFabricProofCanaries(t, root)
		return
	case "base-listener":
		runFabricProofBaseListener(t)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		cancel()
	}()
	config := fabricProofServiceConfig(t, root, os.Getenv(fabricProofCase), os.Getenv(fabricProofJWKS))
	if err := Run(ctx, config, func(ready Ready) error { return json.NewEncoder(os.Stdout).Encode(ready) }); err != nil {
		t.Fatal(err)
	}
}

func runFabricProofBaseListener(t *testing.T) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := json.NewEncoder(os.Stdout).Encode(Ready{
		APIVersion: APIVersion, Event: "listening", Listen: "http://" + listener.Addr().String(),
	}); err != nil {
		t.Fatal(err)
	}
}

func fabricProofReadyPort(t *testing.T, ready Ready) string {
	t.Helper()
	u, err := url.Parse(ready.Listen)
	if err != nil || u == nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
		ready.Event != "listening" || ready.APIVersion != APIVersion {
		t.Fatal("invalid appserver.Run readiness receipt")
	}
	host, port, err := net.SplitHostPort(u.Host)
	value, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || host != "127.0.0.1" || value == 0 || ready.Listen != "http://127.0.0.1:"+port {
		t.Fatal("refusing a non-literal-loopback readiness target")
	}
	return port
}

func exerciseFabricProofRoutes(t *testing.T, apiURL, mode string, fixture fabricProofFixture) {
	t.Helper()
	rt := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	t.Cleanup(rt.CloseIdleConnections)
	client := &http.Client{Transport: rt, Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	scope := strings.Join([]string{deviceInventoryReadCandidateScope, lifecycleRegistryCandidateReadScope,
		"forge:conversations:read", "forge:conversations:write"}, " ")
	token := fixture.identity.token(scope)
	get := func(path string) (int, []byte) {
		return fabricProofRequest(t, client, apiURL, token, http.MethodGet, path, "")
	}
	status, data := get(HealthPath)
	var health healthResponse
	if status != http.StatusOK || json.Unmarshal(data, &health) != nil || health.Status != "ok" {
		t.Fatalf("base health endpoint did not affirm ready: status %d", status)
	}
	for _, path := range []string{deviceInventoryReadCandidatePath, deviceInventoryReadCandidateV2Path, lifecycleRegistryCandidatePath} {
		status, data = get(path)
		if mode == "inventory" {
			assertFabricProofInventoryRead(t, path, status, data, fixture.owner)
		} else {
			assertFabricProofAbsent(t, path, status, data)
		}
	}
	exerciseFabricProofClosedRoutes(t, client, apiURL, fixture.identity, token)
}

func exerciseFabricProofClosedRoutes(
	t *testing.T, client *http.Client, apiURL string, identity conversationTestIdentity, token string,
) {
	t.Helper()
	for _, route := range lifecycleMutationCandidateRoutes() {
		status, data := fabricProofRequest(t, client, apiURL, identity.token(route.scope), route.method, route.path, route.body)
		assertFabricProofAbsent(t, route.path, status, data)
	}
	for _, path := range []string{schedulerSelectionLeasePath, schedulerSelectionLeaseRenewalPath, schedulerSelectionLeaseReleasePath,
		fmt.Sprintf(runnerExecutionBoundaryPath, "conversation-1", "run-1"),
		fmt.Sprintf(runnerTransportAdmissionPath, "conversation-1", "run-1"),
		"/api/v1/devices/enrollments"} {
		status, data := fabricProofRequest(t, client, apiURL, token, http.MethodPost, path, "{}")
		assertFabricProofAbsent(t, path, status, data)
	}
}

func fabricProofRequest(t *testing.T, client *http.Client, apiURL, token, method, path, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, apiURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, data
}

func assertFabricProofAbsent(t *testing.T, path string, status int, data []byte) {
	t.Helper()
	if status != http.StatusNotFound || !bytes.Equal(data, notFoundBody) {
		t.Fatalf("closed path %s did not return exact 404 (%d)", path, status)
	}
}

func assertFabricProofInventoryRead(t *testing.T, path string, status int, data []byte, owner deviceidentity.Owner) {
	t.Helper()
	var row struct {
		Owner               deviceidentity.Owner `json:"owner"`
		OwnerDeclaration    deviceidentity.Owner `json:"owner_declaration"`
		Devices             []json.RawMessage    `json:"devices"`
		States              []json.RawMessage    `json:"states"`
		ExecutionAuthorized bool                 `json:"execution_authorized"`
		ReservationCreated  bool                 `json:"reservation_created"`
		DispatchPerformed   bool                 `json:"dispatch_performed"`
	}
	if status != http.StatusOK || json.Unmarshal(data, &row) != nil ||
		row.ExecutionAuthorized || row.ReservationCreated || row.DispatchPerformed {
		t.Fatalf("inventory did not produce a non-authoritative owner read for %s (%d)", path, status)
	}
	selected, observedOwner := row.Devices, row.OwnerDeclaration
	if path == lifecycleRegistryCandidatePath {
		selected, observedOwner = row.States, row.Owner
	}
	if observedOwner != owner || len(selected) != 1 || !bytes.Contains(selected[0], []byte(`"device-a"`)) {
		t.Fatalf("inventory read did not return the exact selected fixture device for %s", path)
	}
}
