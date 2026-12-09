//go:build linux && !android

package appserver

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const fabricTimeoutWitnessFD = 3

// The separate witness pipe is never owned by exec's WaitDelay machinery.
// EOF proves that the parked tracee (and any inheriting tracer or launcher)
// no longer holds it, not merely that CombinedOutput stopped draining.
func verifyFabricProofTimeout(t *testing.T, launcher fabricProofLauncher) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := launcher.command(ctx, "timeout-init")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.ExtraFiles = []*os.File{writer}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = cmd.Wait()
		}
	}()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	awaitParkedFabricTracee(t, reader)
	start := time.Now()
	timer := time.AfterFunc(150*time.Millisecond, cancel)
	defer timer.Stop()
	waitErr := cmd.Wait()
	waited = true
	requireFabricTimeoutTermination(t, reader, waitErr, ctx.Err(), start, &output)
}

func awaitParkedFabricTracee(t *testing.T, reader *os.File) {
	t.Helper()
	var marker [1]byte
	if err := reader.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(reader, marker[:]); err != nil || marker[0] != 'R' {
		t.Fatalf("traced descendant did not witness readiness: %v", err)
	}
	if err := reader.SetReadDeadline(time.Now().Add(40 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Read(marker[:]); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("witness pipe closed before forced timeout: %v", err)
	}
}

func requireFabricTimeoutTermination(
	t *testing.T, reader *os.File, waitErr, ctxErr error, start time.Time, output *bytes.Buffer,
) {
	t.Helper()
	var killed *exec.ExitError
	if !errors.Is(ctxErr, context.Canceled) || !errors.As(waitErr, &killed) {
		t.Fatalf("launcher did not fail on the scheduled timeout: %v / %v\n%s", waitErr, ctxErr, output)
	}
	status, ok := killed.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatalf("owned namespace launcher did not receive SIGKILL: %v", waitErr)
	}
	deadline := start.Add(3 * time.Second)
	if err := reader.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	var extra [1]byte
	if _, err := reader.Read(extra[:]); !errors.Is(err, io.EOF) || time.Now().After(deadline) {
		t.Fatalf("launcher or nested tracee outlived cleanup budget: %v", err)
	}
	t.Log("forced launcher timeout killed PID namespace init and its separately sessioned tracer/tracee; independent witness closed")
}

func runFabricProofTimeoutInit(t *testing.T) {
	t.Helper()
	requireFabricProofNamespaceInit(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	witness := os.NewFile(fabricTimeoutWitnessFD, "timeout-witness")
	defer witness.Close()
	root := privateTestParent(t)
	// Intentionally no cooperative timeout here. The outer namespace lifetime,
	// not tracer process-group signaling or the stdout pipe, must end this.
	cmd := fabricTraceCommand(context.Background(), root, filepath.Join(root, "trace"), executable, fabricProofTest)
	cmd.Env = append(cmd.Env, fabricProofRole+"=timeout-tracee",
		fabricProofNamespace+"="+os.Getenv(fabricProofNamespace), fabricProofPIDNS+"="+os.Getenv(fabricProofPIDNS))
	cmd.ExtraFiles = []*os.File{witness}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := witness.Close(); err != nil {
		t.Fatal(err)
	}
	t.Fatalf("timeout-control tracer returned before launcher cancellation: %v", cmd.Wait())
}

func parkFabricProofTimeoutTracee(t *testing.T) {
	t.Helper()
	checkFabricProofPrivateNamespace(t)
	rawSID, _, errno := syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)
	sid := int(int32(rawSID)) // Linux returns a signed pid_t.
	if errno != 0 || sid <= 1 || sid == os.Getpid() {
		t.Fatal("timeout control requires a tracee in the nested tracer's separate session")
	}
	witness := os.NewFile(fabricTimeoutWitnessFD, "timeout-witness")
	defer witness.Close()
	if _, err := witness.Write([]byte{'R'}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Second)
	t.Fatal("parked tracee escaped outer timeout")
}
