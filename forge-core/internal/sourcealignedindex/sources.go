package sourcealignedindex

import (
	"cmp"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	maxGoPreimages    = 1_025
	maxGoPreimageSize = 9 << 20
	maxSQLiteBytes    = 256 << 10
	maxPathBytes      = 16 << 10
)

type selectedFile struct {
	content []byte
	profile string
}

func matchPreimages(entries []projectsnapshot.Entry, request Request) ([]preimage, error) {
	want, err := selectedFiles(request)
	if err != nil {
		return nil, err
	}
	return matchEntries(entries, want)
}

func matchEntries(entries []projectsnapshot.Entry, want map[string]selectedFile) ([]preimage, error) {
	result := make([]preimage, 0, len(want))
	for _, entry := range entries {
		file, found := want[entry.Path]
		if !found {
			continue
		}
		record, err := bindPreimage(entry, file)
		if err != nil {
			return nil, err
		}
		result = append(result, record)
		delete(want, entry.Path)
	}
	if len(want) != 0 {
		return nil, fmt.Errorf("source index has selected preimages not admitted by the source spine")
	}
	slices.SortFunc(result, func(a, b preimage) int { return cmp.Compare(a.Path, b.Path) })
	return result, nil
}

func selectedFiles(request Request) (map[string]selectedFile, error) {
	if len(request.GoFiles) == 0 || len(request.GoFiles) > maxGoPreimages ||
		len(request.SQLiteSource) == 0 || len(request.SQLiteSource) > maxSQLiteBytes ||
		!validPathLength(request.SQLitePath) {
		return nil, fmt.Errorf("source index selection is outside profile bounds")
	}
	want := map[string]selectedFile{request.SQLitePath: {request.SQLiteSource, sqliteProfile}}
	goBytesLeft := maxGoPreimageSize
	for i, goFile := range request.GoFiles {
		if !validPathLength(goFile.Path) || len(goFile.Content) > goBytesLeft ||
			i > 0 && request.GoFiles[i-1].Path >= goFile.Path {
			return nil, fmt.Errorf("source index Go preimages exceed bounds or are not strictly path sorted")
		}
		if _, duplicate := want[goFile.Path]; duplicate {
			return nil, fmt.Errorf("source index contributor selections include the same path")
		}
		goBytesLeft -= len(goFile.Content)
		want[goFile.Path] = selectedFile{goFile.Content, goProfile}
	}
	return want, nil
}

func validPathLength(path string) bool { return len(path) > 0 && len(path) <= maxPathBytes }

func bindPreimage(entry projectsnapshot.Entry, file selectedFile) (preimage, error) {
	if entry.Kind != "regular" || entry.ContentSHA256 == nil || entry.Bytes != int64(len(file.content)) ||
		*entry.ContentSHA256 != rawDigest(file.content) {
		return preimage{}, fmt.Errorf("source index preimage is not the exact regular spine entry (%s)", file.profile)
	}
	return preimage{
		Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256,
		EntrySHA256: entry.EntrySHA256, Path: entry.Path, PathSHA256: entry.PathSHA256, Profile: file.profile,
	}, nil
}
