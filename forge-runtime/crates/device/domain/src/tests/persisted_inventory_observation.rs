use super::*;
use serde_json::Value;

fn make_owner(subject: &str) -> SnapshotOwner {
    SnapshotOwner {
        issuer: "issuer".to_owned(),
        subject: subject.to_owned(),
        tenant_id: "tenant".to_owned(),
    }
}

#[allow(clippy::too_many_arguments)] // test builder mirrors the persisted-state fields one-for-one
fn state(
    owner: &SnapshotOwner,
    device_id: &str,
    instance_id: &str,
    approval: DeviceApprovalState,
    cordoned: bool,
    liveness: RunnerLiveness,
    observed_at_ms: u64,
    lease_expires_at_ms: u64,
) -> PersistedInventoryState {
    let device = Device::restore(
        DeviceId::parse(device_id).unwrap(),
        TenantId::parse(owner.tenant_id.clone()).unwrap(),
        approval,
        cordoned,
    );
    let persisted_device = PersistedInventoryDevice::restore(device, owner.clone(), false);
    let capabilities = CapabilitySnapshot::new(
        "Linux",
        "AMD64",
        8,
        7,
        16 * 1024,
        8 * 1024,
        100 * 1024,
        50 * 1024,
        Vec::new(),
        vec!["Go".to_owned(), "Rust".to_owned()],
    )
    .unwrap();
    let runner = RunnerInstance::restore(
        DeviceId::parse(device_id).unwrap(),
        RunnerInstanceId::parse(instance_id).unwrap(),
        1,
        1,
        observed_at_ms,
        lease_expires_at_ms,
        liveness,
        capabilities,
    )
    .unwrap();
    restore_persisted_inventory(1, persisted_device, runner).unwrap()
}

#[test]
fn persisted_inventory_observation_is_owner_bound_sorted_and_read_only() {
    let owner = make_owner("user");
    let first = state(
        &owner,
        "device-b",
        "runner-b",
        DeviceApprovalState::Approved,
        false,
        RunnerLiveness::Online,
        100_000,
        200_000,
    );
    let second = state(
        &owner,
        "device-a",
        "runner-a",
        DeviceApprovalState::Pending,
        true,
        RunnerLiveness::Offline,
        100_000,
        200_000,
    );
    let value =
        build_persisted_inventory_observation(&[first.clone(), second.clone()], &owner, 200_000)
            .unwrap();

    assert_envelope(&value, &owner);
    assert_pending_device(&value.devices[0]);
    assert_read_only_encoding(&value);
}

fn assert_envelope(value: &PersistedInventoryObservation, owner: &SnapshotOwner) {
    assert_eq!(
        value.schema_version,
        PERSISTED_INVENTORY_OBSERVATION_SCHEMA_VERSION
    );
    assert_eq!(
        value.evaluation_mode,
        PERSISTED_INVENTORY_OBSERVATION_EVALUATION_MODE
    );
    assert_eq!(value.evaluated_at_ms, 200_000);
    assert_eq!(
        value.owner_declaration,
        PersistedInventoryObservationOwner::from(owner)
    );
    assert!(value.owner_declaration_unverified);
    assert!(value.inventory_declarations_unverified);
    assert_eq!(value.notice, PERSISTED_INVENTORY_OBSERVATION_NOTICE);
    assert_eq!(value.devices.len(), 2);
}

fn assert_pending_device(candidate: &PersistedInventoryObservationCandidate) {
    assert_eq!(candidate.device.device_id, "device-a");
    assert_eq!(candidate.instance_id, "runner-a");
    assert_eq!(candidate.device.approval_state, "pending");
    assert_eq!(candidate.device.cordon_state, "cordoned");
    assert_eq!(candidate.device.liveness, "offline");
    assert_eq!(candidate.device.runtimes, ["go", "rust"]);
    assert_eq!(
        candidate.device.gpu,
        PersistedInventoryObservationGpu {
            present: false,
            memory_bytes: 0,
            runtime: String::new(),
        }
    );
    assert!(candidate.device.data_residency_zones.is_empty());
    assert_eq!(candidate.device.trust_zone, "unknown");
    assert!(candidate.device.sandbox_levels.is_empty());
    assert_eq!(candidate.device.concurrency_limit, 0);
    assert_eq!(candidate.device.active_concurrency, 0);
}

fn assert_read_only_encoding(value: &PersistedInventoryObservation) {
    assert!(!value.execution_authorized);
    assert!(!value.reservation_created);
    assert!(!value.dispatch_performed);

    let encoded = serde_json::to_value(value).unwrap();
    assert_eq!(
        encoded["schema_version"],
        "forge.device-inventory-observation/v1"
    );
    assert_eq!(encoded["devices"][0]["device"]["device_id"], "device-a");
    assert_eq!(encoded["devices"][1]["device"]["device_id"], "device-b");
    assert!(encoded["execution_authorized"] == Value::Bool(false));
}

#[test]
fn persisted_inventory_observation_rejects_unsafe_or_lossy_values() {
    let owner = make_owner("user");
    let base = state(
        &owner,
        "device-a",
        "runner-a",
        DeviceApprovalState::Approved,
        false,
        RunnerLiveness::Online,
        100_000,
        200_000,
    );
    assert_binding_rejections(&base, &owner);
    assert_future_snapshot_rejected(&base, &owner);

    assert_duplicate_rejections(&base, &owner);

    assert_reserved_rejected(&base, &owner);

    assert_gpu_rejected(&base, &owner);

    assert_unsafe_capability_rejections(&base, &owner);
}

fn assert_binding_rejections(base: &PersistedInventoryState, owner: &SnapshotOwner) {
    assert_eq!(
        build_persisted_inventory_observation(
            std::slice::from_ref(base),
            &make_owner("other"),
            200_000
        ),
        Err(PersistedInventoryObservationError::Persistence(
            PersistenceError::InventoryOwnerMismatch,
        ))
    );
    assert_eq!(
        build_persisted_inventory_observation(std::slice::from_ref(base), owner, 0),
        Err(PersistedInventoryObservationError::InvalidObservation)
    );
    assert_eq!(
        build_persisted_inventory_observation(
            std::slice::from_ref(base),
            owner,
            MAX_PERSISTED_INVENTORY_OBSERVATION_SAFE_INTEGER + 1,
        ),
        Err(PersistedInventoryObservationError::InvalidObservation)
    );
}

fn with_runner(
    base: &PersistedInventoryState,
    observed_at_ms: u64,
    lease_expires_at_ms: u64,
    capabilities: CapabilitySnapshot,
) -> PersistedInventoryState {
    let runner = RunnerInstance::restore(
        base.runner().device_id().clone(),
        base.runner().instance_id().clone(),
        base.runner().generation(),
        base.runner().heartbeat_sequence(),
        observed_at_ms,
        lease_expires_at_ms,
        base.runner().liveness(),
        capabilities,
    )
    .unwrap();
    restore_persisted_inventory(base.revision(), base.device().clone(), runner).unwrap()
}

fn assert_future_snapshot_rejected(base: &PersistedInventoryState, owner: &SnapshotOwner) {
    let future = with_runner(base, 300_000, 400_000, base.runner().capabilities().clone());
    assert_eq!(
        build_persisted_inventory_observation(&[future], owner, 200_000),
        Err(PersistedInventoryObservationError::Persistence(
            PersistenceError::InventoryStatus(InventoryStatusError::SnapshotFromFuture),
        ))
    );
}

fn assert_duplicate_rejections(base: &PersistedInventoryState, owner: &SnapshotOwner) {
    let duplicate_device = state(
        owner,
        "device-a",
        "runner-b",
        DeviceApprovalState::Approved,
        false,
        RunnerLiveness::Online,
        100_000,
        200_000,
    );
    assert_eq!(
        build_persisted_inventory_observation(&[base.clone(), duplicate_device], owner, 200_000),
        Err(PersistedInventoryObservationError::DuplicateDevice)
    );
    let duplicate_instance = state(
        owner,
        "device-b",
        "runner-a",
        DeviceApprovalState::Approved,
        false,
        RunnerLiveness::Online,
        100_000,
        200_000,
    );
    assert_eq!(
        build_persisted_inventory_observation(&[base.clone(), duplicate_instance], owner, 200_000),
        Err(PersistedInventoryObservationError::DuplicateInstance)
    );
}

fn assert_reserved_rejected(base: &PersistedInventoryState, owner: &SnapshotOwner) {
    let reserved_device =
        PersistedInventoryDevice::restore(base.device().device().clone(), owner.clone(), true);
    let reserved =
        restore_persisted_inventory(base.revision(), reserved_device, base.runner().clone())
            .unwrap();
    assert_eq!(
        build_persisted_inventory_observation(&[reserved], owner, 200_000),
        Err(PersistedInventoryObservationError::UnsupportedObservation)
    );
}

fn assert_gpu_rejected(base: &PersistedInventoryState, owner: &SnapshotOwner) {
    let gpu = GpuCapability::new("gpu-a", "vendor", 8, 4).unwrap();
    let capabilities = CapabilitySnapshot::new(
        "linux",
        "amd64",
        8,
        7,
        16 * 1024,
        8 * 1024,
        100 * 1024,
        50 * 1024,
        vec![gpu],
        vec!["go".to_owned()],
    )
    .unwrap();
    let gpu_state = with_runner(
        base,
        base.runner().server_observed_at_ms(),
        base.runner().capability_lease_expires_at_ms(),
        capabilities,
    );
    assert_eq!(
        build_persisted_inventory_observation(&[gpu_state], owner, 200_000),
        Err(PersistedInventoryObservationError::UnsupportedObservation)
    );
}

fn assert_unsafe_capability_rejections(base: &PersistedInventoryState, owner: &SnapshotOwner) {
    for (name, memory, storage) in [
        (
            "unsafe available memory",
            Some(MAX_PERSISTED_INVENTORY_OBSERVATION_SAFE_INTEGER + 1),
            None,
        ),
        (
            "unsafe available storage",
            None,
            Some(MAX_PERSISTED_INVENTORY_OBSERVATION_SAFE_INTEGER + 1),
        ),
    ] {
        let capabilities = CapabilitySnapshot::new(
            "Linux",
            "AMD64",
            8,
            7,
            memory.unwrap_or(16 * 1024),
            memory.unwrap_or(8 * 1024),
            storage.unwrap_or(100 * 1024),
            storage.unwrap_or(50 * 1024),
            Vec::new(),
            vec!["Go".to_owned()],
        )
        .unwrap();
        let value = with_runner(
            base,
            base.runner().server_observed_at_ms(),
            base.runner().capability_lease_expires_at_ms(),
            capabilities,
        );
        assert_eq!(
            build_persisted_inventory_observation(&[value], owner, 200_000),
            Err(PersistedInventoryObservationError::InvalidObservation),
            "{name}"
        );
    }
}
