package reflectioncase

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestRejectsUnboundNativeInputs(t *testing.T) {
	input, original := fixtureInputs(t, 0)
	for _, tc := range nativeMutations(t) {
		t.Run(tc.name, func(t *testing.T) {
			i, c := input, original
			i.CommandWitnesses = slices.Clone(i.CommandWitnesses)
			c.RequiredVerifications = slices.Clone(c.RequiredVerifications)
			tc.mutate(&i, &c)
			i.CaseJSON = canonicalCase(t, c)
			_, err := LockFirstPass(i)
			requireFailure(t, err, tc.reason)
		})
	}
}

type nativeMutation struct {
	name   string
	reason string
	mutate func(*FirstPassInput, *Case)
}

func nativeMutations(t *testing.T) []nativeMutation {
	t.Helper()
	return []nativeMutation{
		{"changed artifact", "exact declared check", func(_ *FirstPassInput, c *Case) {
			c.Binding.ArtifactSHA256 = rawDigest([]byte("a different artifact"))
		}},
		{"changed command", "exact declared check", func(_ *FirstPassInput, c *Case) {
			c.RequiredVerifications[0].CommandSHA256 = rawDigest([]byte("a different command"))
		}},
		{"changed task", "exact replayed ContextPackage scope", func(_ *FirstPassInput, c *Case) {
			c.Binding.TaskID = "different-task"
		}},
		{"changed replay time", "exact replayed ContextPackage scope", func(_ *FirstPassInput, c *Case) {
			c.Binding.AsOfUnixMS++
		}},
		{"noncanonical context request", "ContextPackage request", func(i *FirstPassInput, _ *Case) {
			i.ContextRequestJSON = append(bytes.Clone(i.ContextRequestJSON), '\n')
		}},
		{"mutated native context", "ContextPackage", func(i *FirstPassInput, c *Case) {
			i.ContextPackageJSON = bytes.Replace(i.ContextPackageJSON, []byte(c.Binding.ContextSHA256), []byte(strings.Repeat("1", 64)), 1)
		}},
		{"omitted native assumption", "omitted from case inventory", func(_ *FirstPassInput, c *Case) {
			c.Assumptions = []AssumptionRequirement{}
		}},
		{"noncanonical records", "reflection native records", func(i *FirstPassInput, _ *Case) {
			i.RecordsJSON = append(bytes.Clone(i.RecordsJSON), '\n')
		}},
		{"valid witness for a different command observation", "re-adapt reflection command witness", func(i *FirstPassInput, c *Case) {
			i.CommandWitnesses[0].RequestJSON = commandEvidence(t, c.Binding, 1).RequestJSON()
		}},
		{"witness not selected", "no exact selected EvidenceRecord", func(i *FirstPassInput, _ *Case) {
			i.CommandWitnesses[0].EvidenceID = "different-evidence"
		}},
		{"duplicate witness", "uniquely ordered", func(i *FirstPassInput, _ *Case) {
			i.CommandWitnesses = append(i.CommandWitnesses, i.CommandWitnesses[0])
		}},
		{"oversized context", "native input violates byte bounds", func(i *FirstPassInput, _ *Case) {
			i.ContextRequestJSON = bytes.Repeat([]byte{'x'}, maxPreimageBytes+1)
		}},
	}
}

func TestRejectsNonCanonicalCase(t *testing.T) {
	input, _ := fixtureInputs(t, 0)
	for _, raw := range [][]byte{
		append(bytes.Clone(input.CaseJSON), '\n'),
		bytes.Replace(input.CaseJSON, []byte(`"used_as_guard":true`), []byte(`"used_as_guard":false,"used_as_guard":true`), 1),
		bytes.Replace(input.CaseJSON, []byte(`"case_id"`), []byte(`"CASE_ID"`), 1),
		bytes.Replace(input.CaseJSON, []byte(`"case_id"`), []byte(`"authorization":"approved","case_id"`), 1),
	} {
		i := input
		i.CaseJSON = raw
		_, err := LockFirstPass(i)
		requireFailure(t, err, "exact closed canonical shape")
	}
}

func TestRejectsForgedRouteClosure(t *testing.T) {
	input, _ := fixtureInputs(t, 0)
	locked, lock := canonicalLock(t, input)
	routes := selectRoute(lock, "eval")
	good := canonicalRoutes(t, routes)
	for _, tc := range []struct {
		name  string
		edit  func(RoutingRequest) []byte
		error string
	}{
		{"missing receipt", func(r RoutingRequest) []byte {
			r.Routes = r.Routes[:1]
			return canonicalRoutes(t, r)
		}, "exactly cover"},
		{"foreign finding", func(r RoutingRequest) []byte {
			r.Routes[0].FindingID = "aaaa-foreign-finding"
			return canonicalRoutes(t, r)
		}, "foreign, missing, or non-required"},
		{"wrong lock", func(r RoutingRequest) []byte {
			r.FirstPassSHA256 = rawDigest([]byte("another lock"))
			return canonicalRoutes(t, r)
		}, "exactly cover"},
		{"unknown fields", func(_ RoutingRequest) []byte {
			return bytes.Replace(good, []byte(`"destination":"eval"`), []byte(`"applied":true,"destination":"eval"`), 1)
		}, "exact closed canonical shape"},
		{"direct rule application", func(r RoutingRequest) []byte {
			r.Routes[0].Destination = "apply_rule"
			return unchecked(t, r)
		}, "supported destination and unique strictly ordered"},
		{"duplicate route", func(r RoutingRequest) []byte {
			r.Routes[1] = r.Routes[0]
			return unchecked(t, r)
		}, "supported destination and unique strictly ordered"},
		{"extra receipt", func(r RoutingRequest) []byte {
			r.Routes = append(r.Routes, RoutingChoice{Destination: "eval", FindingID: "zzz-foreign-finding", OwnerRef: "declared-owner"})
			return canonicalRoutes(t, r)
		}, "exactly cover"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := routes
			r.Routes = slices.Clone(r.Routes)
			_, err := BuildReport(input, locked, tc.edit(r), nil)
			requireFailure(t, err, tc.error)
		})
	}
}

func TestRejectsForgedLockAndReportAndUnboundedRationale(t *testing.T) {
	input, _ := fixtureInputs(t, 0)
	locked, lock := canonicalLock(t, input)
	good := canonicalRoutes(t, selectRoute(lock, "eval"))
	lock.Findings = []Finding{}
	lock.FirstPassSHA256 = ""
	lock.FirstPassSHA256 = independentHash("forgeos.governance.r0-reflection-first-pass.v1", unchecked(t, lock))
	forgedLock := unchecked(t, lock)
	_, err := BuildReport(input, forgedLock, canonicalRoutes(t, selectRoute(lock, "eval")), nil)
	requireFailure(t, err, "exact evidence-first reconstruction")
	for _, rationale := range [][]byte{{0xff}, bytes.Repeat([]byte{'x'}, maxRationaleBytes+1)} {
		_, err := BuildReport(input, locked, good, rationale)
		requireFailure(t, err, "byte boundary")
	}
	raw, fake := build(t, input, locked, good, nil)
	fake.RoutingReceipts[0].Applied = true
	fake.ReportSHA256 = ""
	fake.ReportSHA256 = independentHash("forgeos.governance.r0-reflection-report.v1", unchecked(t, fake))
	requireFailure(t, Replay(unchecked(t, fake), input, locked, good, nil), "exact reconstruction")
	requireFailure(t, Replay(raw, input, locked, good, []byte("substituted rationale")), "exact reconstruction")
}

func unchecked(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := encode(value, maxResultBytes)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func requireFailure(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want rejection mentioning %q, got %v", want, err)
	}
}
