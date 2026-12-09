//go:build linux && !android

package appserver

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	fabricProofOptIn     = "FORGE_TEST_FABRIC_NETNS"
	fabricProofRole      = "FORGE_FABRIC_PROOF_ROLE"
	fabricProofNamespace = "FORGE_FABRIC_PROOF_PARENT_NETNS"
	fabricProofPIDNS     = "FORGE_FABRIC_PROOF_PARENT_PIDNS"
	fabricProofTrace     = "FORGE_FABRIC_PROOF_STRACE"
	fabricProofIP        = "FORGE_FABRIC_PROOF_IP"
	fabricProofCase      = "FORGE_FABRIC_PROOF_CASE"
	fabricProofRoot      = "FORGE_FABRIC_PROOF_ROOT"
	fabricProofJWKS      = "FORGE_FABRIC_PROOF_JWKS"
	fabricProofTest      = "^TestDeviceFabricRunNamespaceEffects$"
)

// TestDeviceFabricRunNamespaceEffects is a Linux, opt-in observation of three
// exact appserver.Run configurations, not a device activation or release gate.
// The HTTP client and namespace setup are outside the service trace. The
// service may use its sole announced loopback listener; JWKS is in-memory.
// Run with FORGE_TEST_FABRIC_NETNS=1 and Linux unshare, ip and child strace.
// This witnesses the configured fixture paths and selected syscall attempts
// from this process startup through shutdown, not all possible code paths or
// filesystem aliases, host-wide effects, real devices, or release authority.
func TestDeviceFabricRunNamespaceEffects(t *testing.T) {
	if os.Getenv(fabricProofOptIn) != "1" {
		t.Skip("not executed: opt in with " + fabricProofOptIn + "=1")
	}
	switch os.Getenv(fabricProofRole) {
	case "":
		launchFabricProofNamespace(t)
	case "namespace-probe":
		requireFabricProofNamespaceInit(t)
		fmt.Println("FABRIC_PROOF_ISOLATED")
	case "namespace":
		runFabricProofNamespace(t)
	case "timeout-init":
		runFabricProofTimeoutInit(t)
	case "timeout-tracee":
		parkFabricProofTimeoutTracee(t)
	case "service", "control", "base-listener":
		checkFabricProofPrivateNamespace(t)
		runFabricProofTracee(t)
	default:
		t.Fatal("invalid detached proof role")
	}
}

func launchFabricProofNamespace(t *testing.T) {
	t.Helper()
	launcher := newFabricProofLauncher(t)
	probeCtx, stopProbe := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopProbe()
	probe := launcher.command(probeCtx, "namespace-probe")
	if out, err := probe.CombinedOutput(); err != nil {
		t.Skipf("not executed: private user/network/PID/mount namespaces unavailable: %v (%s)", err, out)
	} else if !strings.Contains(string(out), "FABRIC_PROOF_ISOLATED") {
		t.Fatal("private namespace launcher did not start the guarded test init")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := launcher.command(ctx, "namespace")
	out, err := cmd.CombinedOutput()
	if err == nil && strings.Contains(string(out), "FABRIC_PROOF_NOT_EXECUTED:") {
		t.Skipf("%s", out)
	}
	if err != nil || !strings.Contains(string(out), "FABRIC_PROOF_SERVICE_SCENARIOS_COMPLETED") {
		t.Fatalf("detached namespace run: %v\n%s", err, out)
	}
	t.Logf("%s", out)
	if t.Run("timeout-teardown", func(t *testing.T) { verifyFabricProofTimeout(t, launcher) }) {
		t.Log("FABRIC_PROOF_COMPLETED")
	}
}

type fabricProofLauncher struct {
	unshare, executable, root, ip, strace string
	parentNet, parentPID                  string
}

func newFabricProofLauncher(t *testing.T) fabricProofLauncher {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	parentNet, netErr := os.Readlink("/proc/self/ns/net")
	parentPID, pidErr := os.Readlink("/proc/self/ns/pid")
	if netErr != nil || pidErr != nil {
		t.Skipf("not executed: cannot identify caller network/PID namespace: %v / %v", netErr, pidErr)
	}
	return fabricProofLauncher{
		unshare: fabricProofTool(t, "unshare"), ip: fabricProofTool(t, "ip"), strace: fabricProofTool(t, "strace"),
		executable: executable, root: privateTestParent(t), parentNet: parentNet, parentPID: parentPID,
	}
}

func (launcher fabricProofLauncher) command(ctx context.Context, role string) *exec.Cmd {
	// Killing the owned unshare process kills its PID 1 via --kill-child;
	// Linux then kills every member of that PID namespace, even a separate
	// tracer session. A fresh proc mount is private and gives strace the right
	// PID-relative /proc view. WaitDelay also bounds outer pipe draining.
	cmd := exec.CommandContext(ctx, launcher.unshare, "--user", "--map-root-user", "--net",
		"--pid", "--fork", "--kill-child=SIGKILL", "--mount-proc", "--propagation", "private",
		"--", launcher.executable, "-test.run="+fabricProofTest, "-test.v")
	cmd.Env = append(fabricProofEnvironment(launcher.root), fabricProofRole+"="+role,
		fabricProofNamespace+"="+launcher.parentNet, fabricProofPIDNS+"="+launcher.parentPID,
		fabricProofIP+"="+launcher.ip, fabricProofTrace+"="+launcher.strace)
	cmd.Dir, cmd.WaitDelay = launcher.root, 2*time.Second
	return cmd
}

func fabricProofTool(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		t.Skipf("not executed: %s tool unavailable by absolute path", name)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil || !filepath.IsAbs(path) {
		t.Skipf("not executed: cannot resolve installed %s tool", name)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 ||
		info.Mode().Perm()&0022 != 0 || info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		t.Skipf("not executed: %s tool is not a trusted local executable leaf", name)
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != 0 && owner.Uid != uint32(os.Geteuid()) {
		t.Skipf("not executed: %s tool is not owned by root or the test user", name)
	}
	return path
}

func fabricProofEnvironment(root string) []string {
	return []string{fabricProofOptIn + "=1", "LC_ALL=C", "HOME=" + root, "TMPDIR=" + root,
		"XDG_CONFIG_HOME=" + root, "PATH=" + root, "GODEBUG=netdns=go"}
}

func runFabricProofNamespace(t *testing.T) {
	requireFabricProofNamespaceInit(t)
	requireFabricProofNamespace(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ip := exec.CommandContext(ctx, os.Getenv(fabricProofIP), "link", "set", "dev", "lo", "up")
	ip.WaitDelay = 2 * time.Second
	if out, err := ip.CombinedOutput(); err != nil {
		t.Skipf("FABRIC_PROOF_NOT_EXECUTED: cannot configure private loopback: %v (%s)", err, out)
	}
	requireFabricProofNamespace(t, true)
	probeFabricTraceTool(t)
	base := traceFabricProofBaseListener(t)
	for _, mode := range []string{"nil", "off", "inventory"} {
		t.Run(mode, func(t *testing.T) { verifyFabricProofCase(t, mode, base) })
	}
	t.Run("negative-monitor-control", verifyFabricProofNegativeControl)
	if !t.Failed() {
		fmt.Println("FABRIC_PROOF_SERVICE_SCENARIOS_COMPLETED")
	}
}

func requireFabricProofNamespace(t *testing.T, up bool) {
	t.Helper()
	checkFabricProofPrivateNamespace(t)
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" || ifaces[0].Flags&net.FlagLoopback == 0 {
		t.Fatalf("detached proof requires a loopback-only private namespace: %v", err)
	}
	if up && ifaces[0].Flags&net.FlagUp == 0 {
		t.Fatal("private loopback is not up")
	}
}

func checkFabricProofPrivateNamespace(t *testing.T) {
	t.Helper()
	ns, err := os.Readlink("/proc/self/ns/net")
	parent := os.Getenv(fabricProofNamespace)
	if err != nil || parent == "" || ns == parent {
		t.Fatal("detached proof refused to run outside its private network namespace")
	}
	pidNS, err := os.Readlink("/proc/self/ns/pid")
	parentPID := os.Getenv(fabricProofPIDNS)
	procSelf, procErr := os.Readlink("/proc/self")
	if err != nil || parentPID == "" || pidNS == parentPID ||
		procErr != nil || procSelf != strconv.Itoa(os.Getpid()) {
		t.Fatal("detached proof requires private PID namespace and matching private /proc")
	}
}

func requireFabricProofNamespaceInit(t *testing.T) {
	t.Helper()
	checkFabricProofPrivateNamespace(t)
	if os.Getpid() != 1 {
		t.Fatal("detached proof launcher did not own the PID namespace init")
	}
}
