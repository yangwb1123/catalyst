package appserver

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceplacement"
	"forgeos/forge-core/internal/executionprofile"
	"forgeos/forge-core/internal/runtimebridge"
)

// newAuthenticatedSessionRoutesWithDeviceFabricActivation is the sole
// production assembly seam for owner-scoped device inventory, registry
// placement preflight, optional client-instance observation views, and the
// explicitly accepted execution-admission surface. The ordinary constructor
// remains unchanged and therefore keeps those paths at 404. A caller must
// pass the same accepted activation request already validated by Config and
// an owner-private lifecycle image; this helper evaluates again at the route
// boundary so an accidental future caller cannot bypass the gate.
func newAuthenticatedSessionRoutesWithDeviceFabricActivation(
	client *runtimebridge.Client,
	profiles *executionprofile.Catalog,
	activation *devicefabricgate.Request,
	lifecycleRegistryFile string,
	clientInstanceSessionViewFile string,
	leaseRegistryFiles ...string,
) (http.Handler, error) {
	return newAuthenticatedSessionRoutesWithDeviceFabricActivationAndRunnerAuthority(
		client, profiles, activation, lifecycleRegistryFile, clientInstanceSessionViewFile,
		nil, leaseRegistryFiles...,
	)
}

// newAuthenticatedSessionRoutesWithDeviceFabricActivationAndRunnerAuthority
// is the explicit assembly seam for the future Runner effect boundary. The
// ordinary helper above remains authority-free so existing inventory and
// admission callers cannot accidentally mount this route.
func newAuthenticatedSessionRoutesWithDeviceFabricActivationAndRunnerAuthority(
	client *runtimebridge.Client,
	profiles *executionprofile.Catalog,
	activation *devicefabricgate.Request,
	lifecycleRegistryFile string,
	clientInstanceSessionViewFile string,
	runnerAuthority *devicefabricgate.RunnerAuthorityConfig,
	leaseRegistryFiles ...string,
) (http.Handler, error) {
	return newAuthenticatedSessionRoutesWithDeviceFabricActivationAndRunnerAuthorityWithBackend(
		client, profiles, activation, lifecycleRegistryFile, clientInstanceSessionViewFile,
		runnerAuthority, nil, leaseRegistryFiles...,
	)
}

// newAuthenticatedSessionRoutesWithDeviceFabricActivationAndRunnerAuthorityWithBackend
// is the production assembly seam that binds Runner preview boundaries to the
// durable Runtime Run projection. The compatibility constructor above keeps
// value-only focused tests explicit; Run supplies the backend here.
func newAuthenticatedSessionRoutesWithDeviceFabricActivationAndRunnerAuthorityWithBackend(
	client *runtimebridge.Client,
	profiles *executionprofile.Catalog,
	activation *devicefabricgate.Request,
	lifecycleRegistryFile string,
	clientInstanceSessionViewFile string,
	runnerAuthority *devicefabricgate.RunnerAuthorityConfig,
	runnerBackend conversationBackend,
	leaseRegistryFiles ...string,
) (http.Handler, error) {
	files, err := deviceFabricRouteFilesFor(lifecycleRegistryFile, clientInstanceSessionViewFile, leaseRegistryFiles)
	if err != nil {
		return nil, err
	}
	mode, err := validateDeviceFabricRouteActivation(activation, files, runnerAuthority)
	if err != nil {
		return nil, err
	}
	if mode == devicefabricgate.ModeOff {
		return newAuthenticatedSessionRoutes(client, profiles), nil
	}
	sessions := newAuthenticatedSessionRoutes(client, profiles)
	fabricRoutes := newActivatedDeviceFabricRoutes(sessions, files, mode, activation, runnerAuthority, runnerBackend)
	var assembled http.Handler = fabricRoutes
	if mode == devicefabricgate.ModeExecute {
		var executionBackend conversationBackend
		if client != nil {
			executionBackend = client
		}
		assembled = executionSurface{
			sessions:  fabricRoutes,
			execution: newExecutionRoutes(executionBackend, profiles),
		}
	}
	return assembled, nil
}

type deviceFabricRouteFiles struct {
	lifecycle, clientSession, lease, policy string
}

func deviceFabricRouteFilesFor(lifecycle, clientSession string, leaseRegistryFiles []string) (deviceFabricRouteFiles, error) {
	files := deviceFabricRouteFiles{lifecycle: lifecycle, clientSession: clientSession}
	switch len(leaseRegistryFiles) {
	case 0:
	case 1:
		files.lease = leaseRegistryFiles[0]
	case 2:
		files.lease, files.policy = leaseRegistryFiles[0], leaseRegistryFiles[1]
	default:
		return files, fmt.Errorf("device execution lease/policy registry files may be supplied at most once each")
	}
	return files, nil
}

func (files deviceFabricRouteFiles) validateInactive(runnerAuthority *devicefabricgate.RunnerAuthorityConfig, runnerError string) error {
	if files.lifecycle != "" {
		return fmt.Errorf("device inventory lifecycle registry file requires an enabled activation")
	}
	if files.clientSession != "" {
		return fmt.Errorf("device client-instance session view file requires an enabled activation")
	}
	if files.lease != "" {
		return fmt.Errorf("device execution lease registry file requires an enabled activation")
	}
	if files.policy != "" {
		return fmt.Errorf("device execution policy registry file requires an enabled activation")
	}
	if runnerAuthority != nil && runnerAuthority.Enabled {
		return fmt.Errorf("%s", runnerError)
	}
	return nil
}

func validateDeviceFabricRouteActivation(
	activation *devicefabricgate.Request, files deviceFabricRouteFiles, runnerAuthority *devicefabricgate.RunnerAuthorityConfig,
) (devicefabricgate.Mode, error) {
	if activation == nil {
		return devicefabricgate.ModeOff, files.validateInactive(runnerAuthority, "Runner execution authority requires an enabled activation")
	}
	decision := devicefabricgate.Evaluate(*activation)
	if decision.Mode == devicefabricgate.ModeOff {
		return decision.Mode, files.validateInactive(runnerAuthority, "Runner execution authority requires EXECUTE activation")
	}
	if !decision.Allowed {
		return decision.Mode, fmt.Errorf("device fabric activation blocked (%s): %v", decision.Mode, decision.Reasons)
	}
	if decision.Mode != devicefabricgate.ModeInventory && decision.Mode != devicefabricgate.ModeObserve && decision.Mode != devicefabricgate.ModeExecute {
		return decision.Mode, fmt.Errorf("device fabric route assembly requires inventory, observe, or execute activation (got %s)", decision.Mode)
	}
	if err := files.validateExecution(*activation, decision.Mode, runnerAuthority); err != nil {
		return decision.Mode, err
	}
	return decision.Mode, files.validateReadImages()
}

func (files deviceFabricRouteFiles) validateExecution(
	activation devicefabricgate.Request, mode devicefabricgate.Mode, runnerAuthority *devicefabricgate.RunnerAuthorityConfig,
) error {
	if files.lease != "" {
		if mode != devicefabricgate.ModeExecute {
			return fmt.Errorf("device execution lease registry file requires EXECUTE activation")
		}
		if err := validatePrivateFilePath(files.lease); err != nil {
			return fmt.Errorf("device execution lease registry file: %w", err)
		}
	}
	if files.policy != "" {
		if mode != devicefabricgate.ModeExecute {
			return fmt.Errorf("device execution policy registry file requires EXECUTE activation")
		}
		if err := validatePrivateFilePath(files.policy); err != nil {
			return fmt.Errorf("device execution policy registry file: %w", err)
		}
	}
	if runnerAuthority != nil && runnerAuthority.Enabled {
		if mode != devicefabricgate.ModeExecute {
			return fmt.Errorf("Runner execution authority requires EXECUTE activation")
		}
		if files.lease == "" {
			return fmt.Errorf("Runner execution authority requires an execution lease registry file")
		}
		gate := devicefabricgate.EvaluateRunnerExecution(devicefabricgate.RunnerExecutionGateRequest{
			Activation: activation, Authority: *runnerAuthority,
		})
		if !gate.Allowed {
			return fmt.Errorf("Runner execution authority blocked (%s): %v", gate.Mode, gate.Reasons)
		}
	}
	return nil
}

func (files deviceFabricRouteFiles) validateReadImages() error {
	if files.lifecycle == "" {
		return fmt.Errorf("accepted device fabric activation requires a lifecycle registry file")
	}
	if err := validatePrivateFilePath(files.lifecycle); err != nil {
		return fmt.Errorf("device inventory lifecycle registry file: %w", err)
	}
	if files.clientSession != "" {
		if err := validatePrivateFilePath(files.clientSession); err != nil {
			return fmt.Errorf("device client-instance session view file: %w", err)
		}
	}
	return nil
}

type activatedDeviceFabricRoutes struct {
	sessions                            http.Handler
	lifecycleRegistry                   http.Handler
	v1                                  http.Handler
	v2                                  http.Handler
	registryPlacement                   http.Handler
	clientInstanceSession               http.Handler
	clientInstanceResource              http.Handler
	executeDeviceObservation            http.Handler
	executeRunnerReceipt                http.Handler
	executeRunnerReceiptHistory         http.Handler
	executeRunnerReconciliation         http.Handler
	executeAttemptLeasePreflight        http.Handler
	executeDispatchPlanPreview          http.Handler
	executeRunnerExecutionIntentPreview http.Handler
	executeReconciliation               http.Handler
	executeRunExecutionEvidence         http.Handler
	executeSchedulerSelection           http.Handler
	executeSchedulerLease               http.Handler
	executeSchedulerLeaseRenewal        http.Handler
	executeSchedulerLeaseRelease        http.Handler
	executeRunnerDispatchAdmission      http.Handler
	executeRunnerTransportAdmission     http.Handler
	executeRunnerExecutionBoundary      http.Handler
	executeRunnerAttemptBoundary        http.Handler
	mode                                devicefabricgate.Mode
}

func newActivatedDeviceFabricRoutes(
	sessions http.Handler, files deviceFabricRouteFiles, mode devicefabricgate.Mode,
	activation *devicefabricgate.Request, runnerAuthority *devicefabricgate.RunnerAuthorityConfig, backend conversationBackend,
) *activatedDeviceFabricRoutes {
	routes := &activatedDeviceFabricRoutes{sessions: sessions, mode: mode}
	source := newActivatedPersistedLifecycleRegistryFileSetReadSource(files.lifecycle)
	routes.v1 = newDeviceInventoryReadCandidateRoutes(&deviceInventoryReadCandidateConfig{
		Enabled: true,
		Source:  source,
	})
	routes.v2 = newDeviceInventoryReadCandidateV2Routes(&deviceInventoryReadCandidateV2Config{
		Enabled: true,
		Source:  source,
	})
	routes.registryPlacement = newDevicePlacementRegistryCandidateRoutes(&devicePlacementRegistryCandidateConfig{
		Enabled: true,
		Source:  source,
		Now:     activatedDeviceFabricObservationClock,
	})
	routes.lifecycleRegistry = newActivatedLifecycleRegistryReadRoutes(files.lifecycle)
	routes.addClientInstanceViews(files)
	var policySource devicePlacementPolicyReadSource
	if files.policy != "" {
		// The policy image is a read-only owner-bound join. Mounting it on
		// preview as well as lease keeps the candidate shown to clients equal
		// to the policy that a later fenced claim would evaluate.
		policySource = newPersistedPlacementPolicyFileSource(files.policy)
	}
	if mode == devicefabricgate.ModeExecute {
		routes.addExecutionRoutes(files, source, policySource, activation, runnerAuthority, backend)
	}
	return routes
}

func (routes *activatedDeviceFabricRoutes) addClientInstanceViews(files deviceFabricRouteFiles) {
	if files.clientSession == "" {
		return
	}
	clientInstanceSource := newActivatedClientInstanceSessionViewFileSource(files.clientSession)
	routes.clientInstanceSession = newClientInstanceSessionViewCandidateRoutes(&clientInstanceSessionViewCandidateConfig{
		Enabled: true,
		Source:  clientInstanceSource,
	})
	inventoryReader := persistedLifecycleRegistryInventoryStateReader{
		source: newActivatedPersistedLifecycleRegistryFileSetReadSource(files.lifecycle),
	}
	routes.clientInstanceResource = newClientInstanceResourceViewCandidateRoutes(&clientInstanceResourceViewCandidateConfig{
		Enabled: true,
		Source: activatedClientInstanceResourceViewSource{
			inventory: inventoryReader,
			clients:   clientInstanceSource,
		},
	})
}

// EXECUTE keeps consent and pending-intent admission reviewable. The
// preflight handlers below remain pure projections. A separate lease file
// may explicitly add the fenced scheduler-lease claim; even that route has
// no Runner transport, Run creation, command authorization, or dispatch.
func (routes *activatedDeviceFabricRoutes) addExecutionRoutes(
	files deviceFabricRouteFiles, source deviceInventoryReadV2Source, policySource devicePlacementPolicyReadSource,
	activation *devicefabricgate.Request, runnerAuthority *devicefabricgate.RunnerAuthorityConfig, backend conversationBackend,
) {
	routes.executeDeviceObservation = newSessionDeviceObservationRoutes()
	routes.executeRunnerReceipt = newSessionRunnerReceiptObservationRoutes()
	routes.executeRunnerReceiptHistory = newSessionRunnerReceiptHistoryRoutes()
	routes.executeRunnerReconciliation = newSessionRunnerReconciliationProjectionRoutes()
	routes.executeAttemptLeasePreflight = newRunAttemptLeaseDispatchPreflightRoutes()
	routes.executeDispatchPlanPreview = newRunnerDispatchPlanPreviewRoutes()
	routes.executeRunnerExecutionIntentPreview = newRunnerExecutionIntentPreviewRoutesWithBackend(backend)
	routes.executeReconciliation = newExecutionReconciliationPreviewRoutes()
	routes.executeRunExecutionEvidence = newRunExecutionEvidencePreviewRoutes()
	routes.executeSchedulerSelection = newSchedulerSelectionPreviewRoutes(&schedulerSelectionPreviewConfig{
		Enabled:      true,
		Source:       source,
		PolicySource: policySource,
		Now:          activatedDeviceFabricObservationClock,
		Backend:      backend,
	})
	routes.addLeaseRoutes(files.lease, source, policySource, activation, runnerAuthority, backend)
}

func (routes *activatedDeviceFabricRoutes) addLeaseRoutes(
	leaseRegistryFile string, source deviceInventoryReadV2Source, policySource devicePlacementPolicyReadSource,
	activation *devicefabricgate.Request, runnerAuthority *devicefabricgate.RunnerAuthorityConfig, backend conversationBackend,
) {
	if leaseRegistryFile == "" {
		return
	}
	routes.executeSchedulerLease = newSchedulerSelectionLeaseRoutes(&schedulerSelectionLeaseConfig{
		Enabled: true, Source: source, Now: activatedDeviceFabricObservationClock,
		PolicySource: policySource, RegistryPath: leaseRegistryFile, Backend: backend,
	})
	routes.executeSchedulerLeaseRenewal = newSchedulerSelectionLeaseRenewalRoutes(&schedulerSelectionLeaseConfig{
		Enabled: true, Now: activatedDeviceFabricObservationClock, RegistryPath: leaseRegistryFile,
		Backend: backend,
	})
	routes.executeSchedulerLeaseRelease = newSchedulerSelectionLeaseReleaseRoutes(&schedulerSelectionLeaseConfig{
		Enabled: true, Now: activatedDeviceFabricObservationClock, RegistryPath: leaseRegistryFile,
	})
	routes.executeRunnerDispatchAdmission = newRunnerDispatchAdmissionRoutes(&runnerDispatchAdmissionConfig{
		Enabled: true, Now: activatedDeviceFabricObservationClock, RegistryPath: leaseRegistryFile,
		Backend: backend,
	})
	routes.executeRunnerTransportAdmission = newRunnerTransportAdmissionRoutes(&runnerTransportAdmissionConfig{
		Enabled: true, Now: activatedDeviceFabricObservationClock, RegistryPath: leaseRegistryFile,
		Backend: backend,
	})
	routes.addRunnerAuthorityRoutes(leaseRegistryFile, activation, runnerAuthority, backend)
}

func (routes *activatedDeviceFabricRoutes) addRunnerAuthorityRoutes(
	leaseRegistryFile string, activation *devicefabricgate.Request,
	runnerAuthority *devicefabricgate.RunnerAuthorityConfig, backend conversationBackend,
) {
	if runnerAuthority == nil || !runnerAuthority.Enabled {
		return
	}
	routes.executeRunnerExecutionBoundary = newRunnerExecutionBoundaryRoutes(&runnerExecutionBoundaryConfig{
		Enabled: true, Now: activatedDeviceFabricObservationClock, RegistryPath: leaseRegistryFile,
		Activation: *activation, Authority: *runnerAuthority, Backend: backend,
	})
	routes.executeRunnerAttemptBoundary = newRunnerAttemptBoundaryRoutes(&runnerAttemptBoundaryConfig{
		Enabled: true, Now: activatedDeviceFabricObservationClock, RegistryPath: leaseRegistryFile,
		Activation: *activation, Authority: *runnerAuthority, Backend: backend,
	})
}

func (routes *activatedDeviceFabricRoutes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.EscapedPath() {
	case lifecycleRegistryCandidatePath:
		routes.lifecycleRegistry.ServeHTTP(w, r)
	case deviceInventoryReadCandidatePath:
		routes.v1.ServeHTTP(w, r)
	case deviceInventoryReadCandidateV2Path:
		routes.v2.ServeHTTP(w, r)
	case devicePlacementRegistryCandidatePath:
		routes.registryPlacement.ServeHTTP(w, r)
	case clientInstanceSessionViewCandidatePath:
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.clientInstanceSession)
	case clientInstanceResourceViewCandidatePath:
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.clientInstanceResource)
	case schedulerSelectionPreviewPath:
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.executeSchedulerSelection)
	case schedulerSelectionLeasePath:
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.executeSchedulerLease)
	case schedulerSelectionLeaseRenewalPath:
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.executeSchedulerLeaseRenewal)
	case schedulerSelectionLeaseReleasePath:
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.executeSchedulerLeaseRelease)
	default:
		if routes.mode == devicefabricgate.ModeExecute {
			if routes.serveExecutionObservations(w, r) || routes.serveExecutionBoundaries(w, r) {
				return
			}
		}
		routes.sessions.ServeHTTP(w, r)
	}
}

func (routes *activatedDeviceFabricRoutes) serveExecutionObservations(w http.ResponseWriter, r *http.Request) bool {
	if _, _, ok := sessionDeviceObservationPathIDs(r.URL.EscapedPath()); ok {
		routes.executeDeviceObservation.ServeHTTP(w, r)
		return true
	}
	if _, _, ok := sessionRunnerReceiptObservationPathIDs(r.URL.EscapedPath()); ok {
		routes.executeRunnerReceipt.ServeHTTP(w, r)
		return true
	}
	if _, _, ok := sessionRunnerReceiptHistoryPathIDs(r.URL.EscapedPath()); ok {
		routes.executeRunnerReceiptHistory.ServeHTTP(w, r)
		return true
	}
	if _, _, ok := sessionRunnerReconciliationProjectionPathIDs(r.URL.EscapedPath()); ok {
		routes.executeRunnerReconciliation.ServeHTTP(w, r)
		return true
	}
	if _, _, ok := runAttemptLeaseDispatchPreflightPathIDs(r.URL.EscapedPath()); ok {
		routes.executeAttemptLeasePreflight.ServeHTTP(w, r)
		return true
	}
	if _, _, ok := runnerDispatchPlanPreviewPathIDs(r.URL.EscapedPath()); ok {
		routes.executeDispatchPlanPreview.ServeHTTP(w, r)
		return true
	}
	if _, _, ok := runnerExecutionIntentPreviewPathIDs(r.URL.EscapedPath()); ok {
		routes.executeRunnerExecutionIntentPreview.ServeHTTP(w, r)
		return true
	}
	return false
}

func (routes *activatedDeviceFabricRoutes) serveExecutionBoundaries(w http.ResponseWriter, r *http.Request) bool {
	if _, _, ok := runnerDispatchAdmissionPathIDs(r.URL.EscapedPath()); ok {
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.executeRunnerDispatchAdmission)
		return true
	}
	if _, _, ok := runnerTransportAdmissionPathIDs(r.URL.EscapedPath()); ok {
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.executeRunnerTransportAdmission)
		return true
	}
	if _, _, ok := runnerExecutionBoundaryPathIDs(r.URL.EscapedPath()); ok {
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.executeRunnerExecutionBoundary)
		return true
	}
	if _, _, ok := runnerAttemptBoundaryPathIDs(r.URL.EscapedPath()); ok {
		serveActivatedDeviceFabricOptionalRoute(w, r, routes.executeRunnerAttemptBoundary)
		return true
	}
	if _, _, ok := executionReconciliationPreviewPathIDs(r.URL.EscapedPath()); ok {
		routes.executeReconciliation.ServeHTTP(w, r)
		return true
	}
	if _, _, ok := runExecutionEvidencePreviewPathIDs(r.URL.EscapedPath()); ok {
		routes.executeRunExecutionEvidence.ServeHTTP(w, r)
		return true
	}
	return false
}

func serveActivatedDeviceFabricOptionalRoute(w http.ResponseWriter, r *http.Request, handler http.Handler) {
	if handler == nil {
		writeJSON(w, r, http.StatusNotFound, notFoundBody)
		return
	}
	handler.ServeHTTP(w, r)
}

func activatedDeviceFabricObservationClock(ctx context.Context) (int64, error) {
	if ctx == nil {
		return 0, fmt.Errorf("device fabric observation clock requires a context")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	now := time.Now().UnixMilli()
	if now <= 0 || now > deviceplacement.MaxSafeIntegerMS {
		return 0, fmt.Errorf("device fabric observation time is outside the JSON-safe range")
	}
	return now, nil
}
