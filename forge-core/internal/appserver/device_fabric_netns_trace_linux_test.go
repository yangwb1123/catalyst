//go:build linux && !android

package appserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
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

func fabricTraceCommand(ctx context.Context, root, prefix, executable string, test string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Getenv(fabricProofTrace), "--kill-on-exit",
		"-ff", "-q", "-yy", "-s", "4096", "-o", prefix,
		"-e", "trace=%network,%file,%process,write,writev,pwrite64,pwritev,pwritev2,fchmod,fchown,ftruncate,fallocate,io_uring_setup,io_uring_enter,io_uring_register",
		"-e", "inject=connect,sendto,sendmsg,sendmmsg:error=EPERM",
		"--", executable, "-test.run="+test)
	cmd.Dir, cmd.Env = root, fabricProofEnvironment(root)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func probeFabricTraceTool(t *testing.T) {
	t.Helper()
	root := privateTestParent(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(root, "trace")
	cmd := fabricTraceCommand(ctx, root, prefix, exe, "^$")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("FABRIC_PROOF_NOT_EXECUTED: child-only ptrace/injection unavailable: %v (%s)", err, out)
	}
	paths, err := filepath.Glob(prefix + ".*")
	if err != nil || len(paths) == 0 {
		t.Fatal("trace preflight exited successfully without any child trace")
	}
}

func traceFabricFixture(t *testing.T, fixture fabricProofFixture, role, mode string) (*exec.Cmd, string, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(fixture.root, "trace")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	cmd := fabricTraceCommand(ctx, fixture.root, prefix, exe, fabricProofTest)
	cmd.Env = append(cmd.Env, fabricProofRole+"="+role, fabricProofCase+"="+mode,
		fabricProofNamespace+"="+os.Getenv(fabricProofNamespace), fabricProofRoot+"="+fixture.root,
		fabricProofPIDNS+"="+os.Getenv(fabricProofPIDNS),
		fabricProofJWKS+"="+string(fixture.jwks))
	return cmd, prefix, exe
}

func verifyFabricProofCase(t *testing.T, mode string, base map[string]int) {
	fixture := newFabricProofFixture(t)
	cmd, prefix, exe := traceFabricFixture(t, fixture, "service", mode)
	var errors bytes.Buffer
	cmd.Stderr = &errors
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var ready Ready
	port := ""
	if err := json.NewDecoder(output).Decode(&ready); err != nil {
		t.Errorf("test-owned process did not announce actual Run: %v", err)
	} else {
		t.Run("http", func(t *testing.T) {
			port = fabricProofReadyPort(t, ready)
			exerciseFabricProofRoutes(t, ready.Listen, mode, fixture)
		})
	}
	_ = input.Close()
	remainder, _ := io.ReadAll(io.LimitReader(output, 16<<10))
	if err := cmd.Wait(); err != nil {
		t.Fatalf("traced appserver did not close cleanly: %v\n%s\n%s", err, &errors, remainder)
	}
	fixture.assertUnchanged(t)
	summary := readFabricProofTrace(t, prefix, fixture.root, exe, port)
	summary.requireServiceBoundary(t, mode, base)
}

// The reference process runs one plain Go net.Listen under the identical
// tracer, without appserver, auth, or an HTTP client. Go may use transient
// loopback IPv4/IPv6/MPTCP kernel checks even for a numeric IPv4 listen.
// Only the observed, allowed base profile is exempt.
func traceFabricProofBaseListener(t *testing.T) map[string]int {
	t.Helper()
	fixture := newFabricProofFixture(t)
	cmd, prefix, exe := traceFabricFixture(t, fixture, "base-listener", "")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("plain-listener reference did not execute: %v\n%s", err, out)
	}
	var ready Ready
	if err := json.NewDecoder(bytes.NewReader(out)).Decode(&ready); err != nil {
		t.Fatal("plain-listener reference did not announce loopback readiness")
	}
	port := fabricProofReadyPort(t, ready)
	summary := readFabricProofTrace(t, prefix, fixture.root, exe, port)
	fixture.assertUnchanged(t)
	if !summary.singleBaseListener() || summary.accepted != 0 || summary.registryAccesses != 0 {
		t.Fatalf("plain-listener reference exceeded its closed syscall profile: %+v", summary)
	}
	t.Logf("plain Go loopback listener profile: %v", summary.baseProfile)
	return summary.baseProfile
}

func runFabricProofCanaries(t *testing.T, root string) {
	first, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	dns := &syscall.SockaddrInet4{Port: 53, Addr: [4]byte{127, 0, 0, 1}}
	if err := syscall.Connect(fd, dns); err != syscall.EPERM {
		t.Fatalf("observer did not intercept canary connect: %v", err)
	}
	if err := syscall.Sendto(fd, []byte("local observer canary"), 0, dns); err != syscall.EPERM {
		t.Fatalf("observer did not intercept canary sendto: %v", err)
	}
	file, err := os.OpenFile(fabricProofRegistry(root), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(filepath.Join(root, ".ssh", "config")); err != nil {
		t.Fatal(err)
	}
}

func verifyFabricProofNegativeControl(t *testing.T) {
	fixture := newFabricProofFixture(t)
	cmd, prefix, exe := traceFabricFixture(t, fixture, "control", "")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bounded tracer canaries not evaluated: %v\n%s", err, out)
	}
	fixture.assertUnchanged(t)
	summary := readFabricProofTrace(t, prefix, fixture.root, exe, "")
	if summary.listens != 2 || summary.socketAttempts < 3 || summary.connects == 0 ||
		summary.sends == 0 || summary.registryWriteAttempts == 0 || summary.sshAttempts == 0 {
		t.Fatalf("negative monitor control did not observe all canaries: %+v", summary)
	}
	t.Log("monitor detected extra listeners, UDP/socket/connect/send, writable registry open and SSH config access")
}

type fabricTraceSummary struct {
	execStarts, socketAttempts, binds, listens, accepted int
	connects, sends, registryAccesses, registryReads     int
	registryWriteAttempts, sshAttempts                   int
	primaryTraceClosed                                   bool
	bindRef, listenFD                                    string
	socketRefs                                           map[string]bool
	baseProfile                                          map[string]int
	violations                                           []string
	networkWitness                                       []string
}

func readFabricProofTrace(t *testing.T, prefix, root, executable, port string) fabricTraceSummary {
	t.Helper()
	paths, err := filepath.Glob(prefix + ".*")
	if err != nil || len(paths) == 0 || len(paths) > 128 {
		t.Fatalf("trace thread inventory empty or outside its bound: %v", err)
	}
	summary := fabricTraceSummary{socketRefs: make(map[string]bool), baseProfile: make(map[string]int)}
	for _, path := range paths {
		readFabricProofThread(t, path, root, executable, port, &summary)
	}
	return summary
}

func readFabricProofThread(t *testing.T, path, root, executable, port string, summary *fabricTraceSummary) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(io.LimitReader(file, (2<<20)+1))
	total := 0
	firstExec, last := false, ""
	for scanner.Scan() {
		line := scanner.Text()
		total += len(line) + 1
		if total > 2<<20 {
			t.Fatal("service thread trace exceeded its proof budget")
		}
		firstExec = firstExec || strings.HasPrefix(line, "execve("+strconv.Quote(executable)+",")
		last = line
		summary.observe(line, root, executable, port)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if firstExec {
		summary.primaryTraceClosed = last == "+++ exited with 0 +++"
	}
}

func (s *fabricTraceSummary) singleBaseListener() bool {
	return s.primaryTraceClosed && s.execStarts == 1 && s.socketAttempts > 0 && s.socketAttempts <= 6 && s.binds == 1 && s.listens == 1 &&
		s.socketRefs[s.bindRef] && fabricTraceFD(s.bindRef) == s.listenFD && len(s.violations) == 0 &&
		s.connects == 0 && s.sends == 0 && s.sshAttempts == 0 && s.registryWriteAttempts == 0
}

func (s *fabricTraceSummary) requireServiceBoundary(t *testing.T, mode string, base map[string]int) {
	t.Helper()
	if !s.singleBaseListener() || s.accepted == 0 || !maps.Equal(base, s.baseProfile) {
		t.Fatalf("%s separate base listener or Fabric-effect invariant violated: %+v", mode, s)
	}
	if mode == "inventory" && s.registryReads == 0 || mode != "inventory" && s.registryAccesses != 0 {
		t.Fatalf("%s did not use its intended registry surface: %+v", mode, s)
	}
	t.Logf("%s: one attributed base HTTP listener; tested owner/closed routes; registry read count %d; no traced Fabric effects", mode, s.registryReads)
}

func (s *fabricTraceSummary) observe(line, root, executable, port string) {
	if strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") {
		return
	}
	name, args, found := strings.Cut(line, "(")
	if !found {
		s.violate("unparsed monitored syscall")
		return
	}
	if s.observeNetwork(name, args, port) {
		return
	}
	switch name {
	case "execve":
		s.execStarts++
		if !strings.HasPrefix(args, strconv.Quote(executable)+",") || !strings.HasSuffix(args, "= 0") {
			s.violate("unexpected execve attempt")
		}
	case "execveat", "fork", "vfork", "io_uring_setup", "io_uring_enter", "io_uring_register":
		s.violate(name)
	case "clone", "clone3":
		if !strings.Contains(args, "CLONE_THREAD") {
			s.violate("process creation attempt")
		}
	}
	s.observePaths(name, args, root)
}

func (s *fabricTraceSummary) observeNetwork(name, args, port string) bool {
	annotated := "<TCP:[127.0.0.1:" + port + "]>"
	switch name {
	case "socket":
		s.addNetworkWitness(name, args)
		s.socketAttempts++
		s.observeBaseSocket(args)
	case "bind":
		s.addNetworkWitness(name, args)
		s.observeBaseBind(args)
	case "listen":
		s.addNetworkWitness(name, args)
		s.listens++
		s.listenFD = fabricTraceFD(args)
		if port != "" && (!strings.Contains(args, annotated) || !strings.HasSuffix(args, "= 0")) {
			s.violate("listen not bound to announced base HTTP endpoint")
		}
	case "accept", "accept4":
		if !strings.Contains(args, annotated) {
			s.violate("accept outside base listener")
		}
		if _, result, found := strings.Cut(args, ") = "); found && fabricTraceFD(result) != "" {
			s.accepted++
		}
	case "connect":
		s.connects++
	case "sendto", "sendmsg", "sendmmsg":
		s.sends++
	case "recvfrom", "recvmsg", "recvmmsg", "socketpair":
		s.violate(name)
	case "getsockname", "getpeername", "shutdown", "getsockopt", "setsockopt":
	default:
		return false
	}
	return true
}

func (s *fabricTraceSummary) observeBaseSocket(args string) {
	call, result, ok := strings.Cut(args, ") = ")
	pieces := strings.Split(call, ", ")
	if !ok || len(pieces) != 3 || pieces[1] != "SOCK_STREAM|SOCK_CLOEXEC|SOCK_NONBLOCK" {
		s.violate("non-base socket attempt")
		return
	}
	family, protocol := pieces[0], pieces[2]
	// Candidate TCP listener and Go TCP/MPTCP family probes only; no
	// datagram, raw, Unix, or netlink sockets in the service process.
	if !((family == "AF_INET" && (protocol == "IPPROTO_TCP" || protocol == "IPPROTO_IP" || protocol == "IPPROTO_MPTCP")) ||
		(family == "AF_INET6" && protocol == "IPPROTO_TCP")) {
		s.violate("non-base socket family or protocol")
		return
	}
	outcome := "open"
	if fd := fabricTraceFD(result); fd == "" {
		outcome = "failed"
	} else if family == "AF_INET" {
		s.socketRefs[result] = true
	}
	s.baseProfile["socket:"+family+":"+protocol+":"+outcome]++
}

func (s *fabricTraceSummary) observeBaseBind(args string) {
	switch {
	case strings.Contains(args, "sa_family=AF_INET, sin_port=htons(0), sin_addr=inet_addr(\"127.0.0.1\")") && strings.HasSuffix(args, "= 0"):
		s.binds++
		s.bindRef, _, _ = strings.Cut(args, ", ")
		s.baseProfile["bind:base-ipv4"]++
	case strings.Contains(args, "sa_family=AF_INET6, sin6_port=htons(0),"):
		if strings.Contains(args, `inet_pton(AF_INET6, "::1", &sin6_addr)`) {
			s.baseProfile["bind:ipv6-loopback-probe"]++
		} else if strings.Contains(args, `inet_pton(AF_INET6, "::ffff:127.0.0.1", &sin6_addr)`) {
			s.baseProfile["bind:ipv6-mapped-loopback-probe"]++
		} else {
			s.violate("non-loopback IPv6 bind")
		}
	default:
		s.violate("non-base bind")
	}
}

func (s *fabricTraceSummary) addNetworkWitness(name, args string) {
	if len(s.networkWitness) < 12 {
		s.networkWitness = append(s.networkWitness, name+"("+args)
	}
}

func fabricTraceFD(raw string) string {
	n := strings.IndexAny(raw, "<, ")
	if n != -1 {
		raw = raw[:n]
	}
	if _, err := strconv.ParseUint(raw, 10, 16); err != nil {
		return ""
	}
	return raw
}

func (s *fabricTraceSummary) observePaths(name, args, root string) {
	if strings.Contains(args, "/.ssh") || strings.Contains(args, `".ssh"`) ||
		strings.Contains(args, "/etc/ssh") || strings.Contains(args, "ssh_config") {
		s.sshAttempts++
	}
	if strings.Contains(args, "/etc/resolv.conf") || strings.Contains(args, "/etc/hosts") ||
		strings.Contains(args, "/etc/nsswitch.conf") || strings.Contains(args, "/dev/net/") {
		s.violate("resolver configuration or network device attempt")
	}
	registryDir := filepath.Dir(fabricProofRegistry(root))
	if !strings.Contains(args, registryDir) && !strings.Contains(args, filepath.Base(fabricProofRegistry(root))) &&
		!strings.Contains(args, `"fabric"`) {
		return
	}
	s.registryAccesses++
	switch name {
	case "open", "openat", "openat2":
		if !strings.Contains(args, "O_RDONLY") || strings.Contains(args, "O_WRONLY") || strings.Contains(args, "O_RDWR") ||
			strings.Contains(args, "O_CREAT") || strings.Contains(args, "O_TRUNC") || strings.Contains(args, "O_TMPFILE") ||
			strings.Contains(args, "O_APPEND") {
			s.registryWriteAttempts++
		} else if strings.Contains(args, filepath.Base(fabricProofRegistry(root))) && !strings.Contains(args, "= -1 ") {
			s.registryReads++
		}
	case "access", "faccessat", "faccessat2", "newfstatat", "stat", "lstat", "statx", "readlinkat", "readlink":
		if strings.Contains(args, "W_OK") {
			s.registryWriteAttempts++
		}
	default:
		s.registryWriteAttempts++
	}
}

func (s *fabricTraceSummary) violate(reason string) {
	if len(s.violations) < 16 {
		s.violations = append(s.violations, reason)
	}
}
