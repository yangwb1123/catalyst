package deviceheartbeat

import (
	herror "forgeos/forge-core/internal/devicehearterror"
	"reflect"
	"testing"
)

func TestApplyPreservesBoundaryErrorPrecedenceBeforeCapabilityValidation(t *testing.T) {
	capabilities := validTestCapabilities()
	capabilities.CPUCores = 0
	heartbeat := Heartbeat{
		DeviceID: "device-a", InstanceID: "runner-a", Generation: 1, Sequence: 1,
		Capabilities: capabilities,
	}
	tests := []struct {
		name   string
		device Device
		lease  uint64
		want   error
	}{
		{
			name:   "device mismatch",
			device: Device{DeviceID: "device-foreign", ApprovalState: "approved"},
			lease:  60_000,
			want:   herror.ErrDeviceMismatch,
		},
		{
			name:   "revoked device",
			device: Device{DeviceID: "device-a", ApprovalState: "revoked"},
			lease:  60_000,
			want:   herror.ErrDeviceRevoked,
		},
		{
			name:   "invalid lease",
			device: Device{DeviceID: "device-a", ApprovalState: "approved"},
			lease:  MinLeaseTTLMS - 1,
			want:   herror.ErrInvalidLeaseDuration,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Apply(test.device, nil, heartbeat, 100_000, test.lease); err != test.want {
				t.Fatalf("error=%v, want %v", err, test.want)
			}
		})
	}
}

// identityBoundaryCase is one identity/approval rejection row for the
// boundary-precedence table, kept package-scoped so the table can be assembled
// from cohesive helpers without changing any row's order or values.
type identityBoundaryCase struct {
	name      string
	device    Device
	heartbeat Heartbeat
	want      error
}

func TestApplyRejectsInvalidIdentityAndApprovalBoundariesBeforeCapabilityValidation(t *testing.T) {
	capabilities := validTestCapabilities()
	capabilities.CPUCores = 0
	for _, test := range invalidIdentityAndApprovalBoundaryCases(capabilities) {
		t.Run(test.name, func(t *testing.T) {
			current := &Instance{
				DeviceID: "device-a", InstanceID: "runner-a", Generation: 1, HeartbeatSequence: 1,
				ServerObservedAtMS: 100_000, CapabilityLeaseExpiresAtMS: 160_000,
				Capabilities: validTestCapabilities(),
			}
			if _, err := Apply(test.device, current, test.heartbeat, 110_000, 60_000); err != test.want {
				t.Fatalf("error=%v, want %v", err, test.want)
			}
		})
	}
}

// invalidIdentityAndApprovalBoundaryCases assembles the declared rows in their
// original order: identity shape rows first, then approval and counter rows.
func invalidIdentityAndApprovalBoundaryCases(capabilities CapabilitySnapshot) []identityBoundaryCase {
	return append(identityShapeBoundaryCases(capabilities), approvalBoundaryCases(capabilities)...)
}

func identityShapeBoundaryCases(capabilities CapabilitySnapshot) []identityBoundaryCase {
	return []identityBoundaryCase{
		{
			name:      "empty instance id",
			device:    Device{DeviceID: "device-a", ApprovalState: "approved"},
			heartbeat: Heartbeat{DeviceID: "device-a", Generation: 1, Sequence: 1, Capabilities: capabilities},
			want:      herror.ErrInvalidInstanceID,
		},
		{
			name:   "invalid instance id",
			device: Device{DeviceID: "device-a", ApprovalState: "approved"},
			heartbeat: Heartbeat{
				DeviceID: "device-a", InstanceID: "runner/a", Generation: 1, Sequence: 1,
				Capabilities: capabilities,
			},
			want: herror.ErrInvalidInstanceID,
		},
		{
			name:      "invalid device id",
			device:    Device{DeviceID: "", ApprovalState: "approved"},
			heartbeat: Heartbeat{DeviceID: "", InstanceID: "runner-a", Generation: 1, Sequence: 1, Capabilities: capabilities},
			want:      herror.ErrInvalidDeviceID,
		},
	}
}

func approvalBoundaryCases(capabilities CapabilitySnapshot) []identityBoundaryCase {
	return []identityBoundaryCase{
		{
			name:   "unknown approval state",
			device: Device{DeviceID: "device-a", ApprovalState: "quarantined"},
			heartbeat: Heartbeat{
				DeviceID: "device-a", InstanceID: "runner-a", Generation: 1, Sequence: 1,
				Capabilities: capabilities,
			},
			want: herror.ErrUnknownApproval,
		},
		{
			name:   "zero generation with prior observation",
			device: Device{DeviceID: "device-a", ApprovalState: "approved"},
			heartbeat: Heartbeat{
				DeviceID: "device-a", InstanceID: "runner-a", Generation: 0, Sequence: 2,
				Capabilities: capabilities,
			},
			want: herror.ErrGenerationMustStartAtOne,
		},
		{
			name:   "zero sequence with prior observation",
			device: Device{DeviceID: "device-a", ApprovalState: "approved"},
			heartbeat: Heartbeat{
				DeviceID: "device-a", InstanceID: "runner-a", Generation: 1, Sequence: 0,
				Capabilities: capabilities,
			},
			want: herror.ErrSequenceMustStartAtOne,
		},
	}
}

func TestApplyAcceptsKnownPendingApprovalAsPureHeartbeatInput(t *testing.T) {
	for _, approval := range []string{"pending", "approved"} {
		t.Run(approval, func(t *testing.T) {
			instance, err := Apply(Device{DeviceID: "device-a", ApprovalState: approval}, nil, Heartbeat{
				DeviceID: "device-a", InstanceID: "runner-a", Generation: 1, Sequence: 1,
				Capabilities: validTestCapabilities(),
			}, 100_000, 60_000)
			if err != nil {
				t.Fatalf("known approval %q rejected: %v", approval, err)
			}
			if instance.DeviceID != "device-a" || instance.InstanceID != "runner-a" {
				t.Fatalf("accepted instance=%#v", instance)
			}
		})
	}
}

func TestCommitInheritsHeartbeatBoundaryValidationWithoutReplacingCurrent(t *testing.T) {
	current := &PersistedInstance{Revision: 1, Instance: Instance{
		DeviceID: "device-a", InstanceID: "runner-a", Generation: 1, HeartbeatSequence: 1,
		ServerObservedAtMS: 100_000, CapabilityLeaseExpiresAtMS: 160_000,
		Capabilities: validTestCapabilities(),
	}}
	original := *current
	result, err := Commit(Device{DeviceID: "device-a", ApprovalState: "approved"}, current, 1, Heartbeat{
		DeviceID: "device-a", InstanceID: "", Generation: 1, Sequence: 2,
		Capabilities: validTestCapabilities(),
	}, 110_000, 60_000)
	if err != herror.ErrInvalidInstanceID || result.Revision != 0 || result.Instance.DeviceID != "" {
		t.Fatalf("result=%#v err=%v, want zero result and %v", result, err, herror.ErrInvalidInstanceID)
	}
	if !reflect.DeepEqual(*current, original) {
		t.Fatalf("boundary rejection replaced current: got=%#v want=%#v", *current, original)
	}

	result, err = Commit(Device{DeviceID: "device-a", ApprovalState: "unknown"}, current, 1, Heartbeat{
		DeviceID: "device-a", InstanceID: "runner-a", Generation: 1, Sequence: 2,
		Capabilities: validTestCapabilities(),
	}, 110_000, 60_000)
	if err != herror.ErrUnknownApproval || result.Revision != 0 || result.Instance.DeviceID != "" {
		t.Fatalf("unknown approval result=%#v err=%v, want zero result and %v", result, err, herror.ErrUnknownApproval)
	}
	if !reflect.DeepEqual(*current, original) {
		t.Fatalf("unknown approval rejection replaced current: got=%#v want=%#v", *current, original)
	}
}
