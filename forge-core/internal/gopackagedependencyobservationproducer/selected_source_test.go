package gopackagedependencyobservationproducer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/gitworktreesource"
	"forgeos/forge-core/internal/gopackagegraph"
)

func TestProduceWithSelectedSourceReturnsCompleteOwnedPreimages(t *testing.T) {
	root, _ := producerFixture(t)
	before := producerGitOutput(t, root, "status", "--porcelain=v1", "-z")
	production, files, err := ProduceWithSelectedSource(context.Background(), root, ".", "run-retained")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"broken.go", "deleted/keep.go", "go.mod", "main.go", "multi/a.go",
		"multi/b.go", "p/external_test.go", "p/p.go", "p/p_linux.go", "p/p_test.go"}
	selected := make([]string, 0, len(files))
	source := producerFixtureFiles()
	for _, file := range files {
		selected = append(selected, file.Path)
		digest := sha256.Sum256(file.Content)
		if string(file.Content) != source[file.Path] || file.SHA256 != hex.EncodeToString(digest[:]) {
			t.Fatalf("wrong selected bytes or digest for %q", file.Path)
		}
	}
	if !slices.Equal(selected, want) {
		t.Fatalf("selected source paths=%q want %q", selected, want)
	}
	original := production.ProductionJSON()
	files[0].Content[0] ^= 1
	if !bytes.Equal(original, production.ProductionJSON()) {
		t.Fatal("mutating caller-owned source changed the production")
	}
	if after := producerGitOutput(t, root, "status", "--porcelain=v1", "-z"); !bytes.Equal(before, after) {
		t.Fatal("capture changed the Git worktree")
	}
}

func TestProduceWithSelectedSourceUsesSingleBoundedPassWithoutWireDrift(t *testing.T) {
	root, environment := producerFixture(t)
	start := func() time.Time { return time.UnixMilli(1_700_000_000_123) }
	captures, reads := 0, 0
	capture := func(ctx context.Context, path string, env []string) (gitworktreesource.Snapshot, error) {
		captures++
		return gitworktreesource.Capture(ctx, path, env)
	}
	read := func(ctx context.Context, snap gitworktreesource.Snapshot, paths []string,
		limits gitworktreesource.RegularReadLimits) ([]gitworktreesource.RegularFile, error) {
		reads++
		return gitworktreesource.ReadRegularFiles(ctx, snap, paths, limits)
	}
	production, _, err := produceWithSelectedSource(
		context.Background(), root, ".", "run-identical", environment, start, capture, read)
	if err != nil || captures != 2 || reads != 2 {
		t.Fatalf("capture calls=%d read calls=%d error=%v", captures, reads, err)
	}
	legacy, err := produceWith(context.Background(), root, ".", "run-identical", environment, start,
		gitworktreesource.Capture, gitworktreesource.ReadRegularFiles)
	if err != nil || !bytes.Equal(legacy.ProductionJSON(), production.ProductionJSON()) {
		t.Fatalf("selected source changed the legacy production bytes: %v", err)
	}
}

func TestProduceWithSelectedSourceReturnsNothingOnPostReadDrift(t *testing.T) {
	root, environment := producerFixture(t)
	captures := 0
	capture := func(ctx context.Context, path string, env []string) (gitworktreesource.Snapshot, error) {
		captures++
		if captures == 2 {
			writeProducerFile(t, root, "main.go", "package main\n// source changed after the read\n")
		}
		return gitworktreesource.Capture(ctx, path, env)
	}
	production, files, err := produceWithSelectedSource(context.Background(), root, ".", "run-drift",
		environment, time.Now, capture, gitworktreesource.ReadRegularFiles)
	if captures != 2 || err == nil || !strings.Contains(err.Error(), "source changed") ||
		production != nil || files != nil {
		t.Fatalf("capture calls=%d production=%v file count=%d error=%v", captures, production, len(files), err)
	}
}

func TestProduceWithSelectedSourceDoesNotReturnAnOversizedPartialSourceSet(t *testing.T) {
	root, _ := producerFixture(t)
	writeProducerFile(t, root, "oversized.go", strings.Repeat(" ", int(gopackagegraph.ReadLimits().GoFileBytes)+1))
	legacy, err := Produce(context.Background(), root, ".", "run-legacy-diagnostic")
	if err != nil || !containsDiagnostic(legacy.Package().GraphObservation.Diagnostics, "oversized.go") {
		t.Fatalf("legacy producer failed to preserve its oversized-file diagnostic: %v", err)
	}
	production, files, err := ProduceWithSelectedSource(context.Background(), root, ".", "run-complete-source")
	if err == nil || !strings.Contains(err.Error(), "exceed readable") || production != nil || files != nil {
		t.Fatalf("incomplete selected source was returned: production=%v count=%d error=%v",
			production, len(files), err)
	}
}
