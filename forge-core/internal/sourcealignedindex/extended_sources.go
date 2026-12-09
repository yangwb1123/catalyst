package sourcealignedindex

import (
	"fmt"

	"forgeos/forge-core/internal/apicontractlexical"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

func matchExtendedPreimages(entries []projectsnapshot.Entry, request ExtendedRequest) ([]preimage, error) {
	want, err := selectedFiles(Request{
		GoFiles: request.GoFiles, SQLitePath: request.SQLitePath, SQLiteSource: request.SQLiteSource,
	})
	if err != nil {
		return nil, err
	}
	for _, candidate := range []struct {
		file    ContractSource
		profile string
	}{{request.Event, eventProfile}, {request.HTTP, httpProfile}} {
		if !validPathLength(candidate.file.Path) || len(candidate.file.Source) == 0 ||
			len(candidate.file.Source) > maxContractBytes {
			return nil, fmt.Errorf("extended source index contract preimage is outside profile bounds")
		}
		if _, duplicate := want[candidate.file.Path]; duplicate {
			return nil, fmt.Errorf("extended source index contributor paths must be distinct")
		}
		want[candidate.file.Path] = selectedFile{candidate.file.Source, candidate.profile}
	}
	return matchEntries(entries, want)
}

func (p *ExtendedProjection) refreshDocuments(previous *ExtendedProjection, request ExtendedRequest, reuse *Reuse) error {
	var sql *sqlitemigrationlexical.Projection
	var event, http *apicontractlexical.Projection
	if previous != nil {
		sql, event, http = previous.sqlite, previous.event, previous.http
	}
	var err error
	p.sqlite, reuse.SQLite, err = sqlitemigrationlexical.Refresh(sql, request.ProjectProduction,
		request.SQLiteSource, request.SQLitePath, request.SQLiteConstant)
	if err != nil {
		return fmt.Errorf("extended source index SQLite projection: %w", err)
	}
	p.event, reuse.Event, err = apicontractlexical.Refresh(event, apicontractlexical.Request{
		ProjectProduction: request.ProjectProduction, Path: request.Event.Path,
		ContractSource: request.Event.Source, Profile: eventProfile,
	})
	if err != nil {
		return fmt.Errorf("extended source index event projection: %w", err)
	}
	p.http, reuse.HTTP, err = apicontractlexical.Refresh(http, apicontractlexical.Request{
		ProjectProduction: request.ProjectProduction, Path: request.HTTP.Path,
		ContractSource: request.HTTP.Source, Profile: httpProfile,
	})
	if err != nil {
		return fmt.Errorf("extended source index HTTP projection: %w", err)
	}
	return nil
}
