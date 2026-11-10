package appserver

import (
	"bytes"
	"context"
	"fmt"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	"forgeos/forge-core/internal/deviceplacement"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	"forgeos/forge-core/internal/statefs"
	"path/filepath"
)

// activatedClientInstanceSessionViewFileSource is the read-only production
// adapter for the accepted device-fabric assembly. The file is an explicit
// owner-private declaration image; it is never treated as an installation
// registry, authentication proof, or Prompt/session authority.
type activatedClientInstanceSessionViewFileSource struct {
	path string
}

func newActivatedClientInstanceSessionViewFileSource(
	path string,
) activatedClientInstanceSessionViewFileSource {
	return activatedClientInstanceSessionViewFileSource{path: filepath.Clean(path)}
}

func (source activatedClientInstanceSessionViewFileSource) readOwnedClientInstanceSessionView(
	ctx context.Context,
	owner sessionOwner,
) (placementclient.ClientInstanceSessionViewObservation, error) {
	if ctx == nil {
		return placementclient.ClientInstanceSessionViewObservation{}, fmt.Errorf("client-instance declaration source requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementclient.ClientInstanceSessionViewObservation{}, err
	}
	data, err := readPrivateClientInstanceSessionViewFile(source.path)
	if err != nil {
		return placementclient.ClientInstanceSessionViewObservation{}, err
	}
	declared, err := placementclient.DecodeClientInstanceSessionView(bytes.NewReader(data))
	if err != nil {
		return placementclient.ClientInstanceSessionViewObservation{}, fmt.Errorf("client-instance declaration image is invalid: %w", err)
	}
	expected := owner.placementOwner()
	if declared.Owner != expected {
		return placementclient.ClientInstanceSessionViewObservation{}, fmt.Errorf("client-instance declaration owner does not match the authenticated owner")
	}
	instances := cloneClientInstanceSessionViewInstances(declared.Instances)
	return placementclient.ObserveClientInstanceSessionView(placementclient.ClientInstanceSessionViewRequest{
		Owner: expected, Instances: instances,
	})
}

type activatedClientInstanceResourceViewSource struct {
	inventory clientInstanceResourceViewStateReader
	clients   clientInstanceSessionViewReadSource
}

func (source activatedClientInstanceResourceViewSource) readOwnedClientInstanceResourceView(
	ctx context.Context,
	owner sessionOwner,
) (placementclient.ClientInstanceResourceViewObservation, error) {
	if ctx == nil {
		return placementclient.ClientInstanceResourceViewObservation{}, fmt.Errorf("client-instance resource source requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementclient.ClientInstanceResourceViewObservation{}, err
	}
	if source.inventory == nil || source.clients == nil {
		return placementclient.ClientInstanceResourceViewObservation{}, fmt.Errorf("client-instance resource source is unavailable")
	}
	clients, err := source.clients.readOwnedClientInstanceSessionView(ctx, owner)
	if err != nil {
		return placementclient.ClientInstanceResourceViewObservation{}, err
	}
	states, err := source.inventory.readStates(ctx, owner)
	if err != nil {
		return placementclient.ClientInstanceResourceViewObservation{}, err
	}
	return placementclient.BuildPersistedInventoryClientInstanceResourceView(
		states,
		inventorysnapshot.SnapshotOwner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		clients.Instances,
	)
}

func readPrivateClientInstanceSessionViewFile(path string) ([]byte, error) {
	file, present, err := statefs.InspectRegular(path)
	if err != nil {
		return nil, fmt.Errorf("client-instance declaration image is invalid: %w", err)
	}
	if !present {
		return nil, fmt.Errorf("client-instance declaration image is missing")
	}
	directory, present, err := statefs.InspectDir(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("client-instance declaration image is invalid: %w", err)
	}
	if !present || directory.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("client-instance declaration image parent is not private")
	}
	if file.Mode().Perm() != 0o600 {
		return nil, fmt.Errorf("client-instance declaration image mode must be 0600")
	}
	data, present, err := statefs.ReadRegularUnmodified(path, deviceplacement.MaxRequestBytes)
	if err != nil {
		return nil, fmt.Errorf("client-instance declaration image is invalid: %w", err)
	}
	if !present {
		return nil, fmt.Errorf("client-instance declaration image is missing")
	}
	return data, nil
}
