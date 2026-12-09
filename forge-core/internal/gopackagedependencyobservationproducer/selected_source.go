package gopackagedependencyobservationproducer

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"forgeos/forge-core/internal/gitworktreesource"
)

// ProduceWithSelectedSource opts into retaining the selected go.mod and Go
// file preimages from Produce's own bounded observation. It returns them in
// strict path order only when the complete production and source set succeed.
// The returned bytes are caller-owned, not a second capture or evidence of
// atomicity, currentness, or a selected build.
func ProduceWithSelectedSource(
	ctx context.Context,
	repositoryRoot, moduleDirectory, runID string,
) (*Production, []gitworktreesource.RegularFile, error) {
	return produceWithSelectedSource(ctx, repositoryRoot, moduleDirectory, runID,
		os.Environ(), time.Now, gitworktreesource.Capture, gitworktreesource.ReadRegularFiles)
}

func produceWithSelectedSource(
	ctx context.Context,
	repositoryRoot, moduleDirectory, runID string,
	environ []string,
	clock func() time.Time,
	captureSource sourceCapture,
	readRegular regularReader,
) (*Production, []gitworktreesource.RegularFile, error) {
	if readRegular == nil {
		return nil, nil, fmt.Errorf("selected source reader is unavailable")
	}
	capture := selectedSourceReads{read: readRegular}
	production, err := produceWith(ctx, repositoryRoot, moduleDirectory, runID,
		environ, clock, captureSource, capture.record)
	if err != nil {
		return nil, nil, err
	}
	if int64(len(capture.files)) != 1+production.packageValue.GraphObservation.Coverage.RegularGoFilesSelected {
		return nil, nil, fmt.Errorf("selected Go sources exceed readable dependency capture bounds")
	}
	slices.SortFunc(capture.files, func(left, right gitworktreesource.RegularFile) int {
		return cmp.Compare(left.Path, right.Path)
	})
	return production, capture.files, nil
}

type selectedSourceReads struct {
	read  regularReader
	files []gitworktreesource.RegularFile
}

func (capture *selectedSourceReads) record(
	ctx context.Context, snapshot gitworktreesource.Snapshot,
	paths []string, limits gitworktreesource.RegularReadLimits,
) ([]gitworktreesource.RegularFile, error) {
	files, err := capture.read(ctx, snapshot, paths, limits)
	if err != nil {
		return nil, err
	}
	if len(files) != len(paths) {
		return nil, fmt.Errorf("selected source read did not return the exact path set")
	}
	for index, file := range files {
		if file.Path != paths[index] {
			return nil, fmt.Errorf("selected source read did not return paths in requested order")
		}
	}
	// ReadRegularFiles owns these buffers, and graphRegularFile independently
	// copies them for analysis. The sealed production retains no source bytes.
	capture.files = append(capture.files, files...)
	return files, nil
}
