package eventtopology

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

const testRegistryPath = "contracts/event-topology.json"

func TestEventRegistryBindsExactIncludedRegularPreimage(t *testing.T) {
	exact := sampleRegistry()
	raw := registryJSON(t, exact)
	envelope := registryEnvelope(raw)
	declaration, proof, err := bindRegistry(envelope, testRegistryPath, raw)
	if err != nil {
		t.Fatal(err)
	}
	entry := envelope.Snapshot.SourceManifest.Entries[0]
	want := registryEvidence{
		Bytes: int64(len(raw)), ContentSHA256: registryRawDigest(raw), EndByte: len(raw),
		EntrySHA256: entry.EntrySHA256, Path: entry.Path, PathSHA256: entry.PathSHA256,
	}
	if declaration == nil || proof == nil || *proof != want || !bytes.Equal(raw, registryJSON(t, *declaration)) {
		t.Fatalf("lost exact registry or source proof: %#v, %#v", declaration, proof)
	}
}

func TestEventRegistryOmissionCannotClaimExplicitBinding(t *testing.T) {
	raw := registryJSON(t, sampleRegistry())
	envelope := registryEnvelope(raw)
	for _, name := range []string{"", "contracts/missing-registry.json"} {
		if doc, proof, err := bindRegistry(envelope, name, nil); doc != nil || proof != nil || err != nil {
			t.Fatal("omitted/unobserved source did not remain an unknown binding")
		}
	}
	envelope.Snapshot.SourceManifest.Entries[0].Kind = "tracked_absent"
	if doc, proof, err := bindRegistry(envelope, testRegistryPath, nil); doc != nil || proof != nil || err != nil {
		t.Fatal("tracked absence did not remain an unknown binding")
	}
	assertRegistryBindingRejects(t, envelope, testRegistryPath, raw)
}

func TestEventRegistryRejectsUnboundBytesAndAmbiguousCapturePaths(t *testing.T) {
	raw := registryJSON(t, sampleRegistry())
	envelope := registryEnvelope(raw)
	changed := bytes.Replace(raw, []byte("order-bus"), []byte("order-xxx"), 1)
	if len(changed) != len(raw) || bytes.Equal(raw, changed) {
		t.Fatal("bad same-size adversarial fixture")
	}
	assertRegistryBindingRejects(t, envelope, testRegistryPath, changed)
	assertRegistryBindingRejects(t, envelope, testRegistryPath, nil)
	assertRegistryBindingRejects(t, envelope, "copy/event-topology.json", raw)
	assertRegistryBindingRejects(t, envelope, "contracts/../contracts/event-topology.json", raw)
	assertRegistryBindingRejects(t, envelope, "", raw)
	envelope.Snapshot.SourceManifest.Entries = append(envelope.Snapshot.SourceManifest.Entries,
		envelope.Snapshot.SourceManifest.Entries[0])
	assertRegistryBindingRejects(t, envelope, testRegistryPath, raw)
}

func TestEventRegistryCanonicalClosedShape(t *testing.T) {
	raw := registryJSON(t, sampleRegistry())
	for _, exact := range [][]byte{
		append(bytes.Clone(raw), '\n'),
		append(bytes.Clone(raw), ' ', '{', '}'),
		bytes.Replace(raw, []byte(`"event_name"`), []byte(`"\u0065vent_name"`), 1),
		bytes.Replace(raw, []byte(`"event_name":"OrderStatusChanged"`), []byte(`"event_name":"OrderStatusChanged","event_name":"OrderStatusChanged"`), 1),
		bytes.Replace(raw, []byte(`"event_name":"OrderStatusChanged"`), []byte(`"event_name":"OrderStatusChanged","approved":true`), 1),
	} {
		if bytes.Equal(exact, raw) {
			t.Fatal("bad canonical adversarial fixture")
		}
		assertRegistryBindingRejects(t, registryEnvelope(exact), testRegistryPath, exact)
	}
}

func TestEventRegistryRejectsAmbiguousReceiverAndUnsupportedNames(t *testing.T) {
	for _, edit := range []func(*registryDocument){
		func(doc *registryDocument) { doc.Receivers = nil },
		func(doc *registryDocument) { doc.Receivers[0], doc.Receivers[1] = doc.Receivers[1], doc.Receivers[0] },
		func(doc *registryDocument) { doc.Receivers[1].Role = doc.Receivers[0].Role },
		func(doc *registryDocument) { doc.Receivers[1].Endpoint = doc.Receivers[0].Endpoint },
		func(doc *registryDocument) { doc.Receivers[0].Endpoint = doc.Sender },
		func(doc *registryDocument) { doc.Receivers[0].Role = "Payment" },
		func(doc *registryDocument) { doc.Sender.Path = "/contracts/orders.json" },
		func(doc *registryDocument) { doc.Sender.Path = "D:/contracts/orders.json" },
		func(doc *registryDocument) { doc.Sender.Path = "contracts//orders.json" },
		func(doc *registryDocument) { doc.Sender.Path = "contracts\\orders.json" },
		func(doc *registryDocument) { doc.Sender.ApplicationID = "https://example.test/orders" },
		func(doc *registryDocument) { doc.Sender.ApplicationID = "urn:forgeos::orders" },
		func(doc *registryDocument) { doc.Sender.OperationID = ".." },
		func(doc *registryDocument) { doc.Sender.OperationID = strings.Repeat("x", maxRegistryIdentity+1) },
		func(doc *registryDocument) { doc.TransportID = "fixture broker" },
		func(doc *registryDocument) { doc.EventName = "OrderStatusChanged\n" },
		func(doc *registryDocument) { doc.APIVersion += "-unknown" },
	} {
		doc := sampleRegistry()
		edit(&doc)
		raw := registryJSON(t, doc)
		assertRegistryBindingRejects(t, registryEnvelope(raw), testRegistryPath, raw)
	}
}

func TestEventRegistryAllowsExplicitEmptyReceiversWithoutClaim(t *testing.T) {
	doc := sampleRegistry()
	doc.Receivers = []registryReceiver{}
	raw := registryJSON(t, doc)
	observed, proof, err := bindRegistry(registryEnvelope(raw), testRegistryPath, raw)
	if err != nil || observed == nil || proof == nil || len(observed.Receivers) != 0 {
		t.Fatal("an explicit registry without any declared receiver did not remain partial")
	}
}

func TestEventRegistryBoundaries(t *testing.T) {
	doc := sampleRegistry()
	doc.Receivers = nil
	for i := 0; i <= maxRegistryRoles; i++ {
		name := "receiver-" + string(rune('a'+i/10)) + string(rune('0'+i%10))
		doc.Receivers = append(doc.Receivers, registryReceiver{
			Endpoint: Endpoint{"urn:forgeos:" + name, "onStatusChanged", "contracts/" + name + ".json"},
			Role:     name,
		})
	}
	raw := registryJSON(t, doc)
	assertRegistryBindingRejects(t, registryEnvelope(raw), testRegistryPath, raw)
	doc.Receivers = doc.Receivers[:maxRegistryRoles]
	raw = registryJSON(t, doc)
	if result, _, err := bindRegistry(registryEnvelope(raw), testRegistryPath, raw); err != nil ||
		len(result.Receivers) != maxRegistryRoles {
		t.Fatal("exact receiver count ceiling should pass")
	}
	oversize := append(raw, bytes.Repeat([]byte{' '}, maxRegistryBytes-len(raw)+1)...)
	assertRegistryBindingRejects(t, registryEnvelope(oversize), testRegistryPath, oversize)
}

func assertRegistryBindingRejects(t *testing.T, envelope projectsnapshot.Envelope, path string, raw []byte) {
	t.Helper()
	if doc, proof, err := bindRegistry(envelope, path, raw); err == nil || doc != nil || proof != nil {
		t.Fatalf("registry acquired evidence on invalid binding %q", path)
	}
}

func sampleRegistry() registryDocument {
	return registryDocument{
		APIVersion: registryAPI, EventName: "OrderStatusChanged", TransportID: "fixture-order-bus-v1",
		Sender: Endpoint{"urn:forgeos:orders", "publishStatusChanged", "contracts/orders.json"},
		Receivers: []registryReceiver{
			{Endpoint: Endpoint{"urn:forgeos:inventory", "onOrderStatusChanged", "contracts/inventory.json"}, Role: "inventory"},
			{Endpoint: Endpoint{"urn:forgeos:payment", "onOrderStatusChanged", "contracts/payment.json"}, Role: "payment"},
		},
	}
}

func registryJSON(t *testing.T, doc registryDocument) []byte {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func registryEnvelope(raw []byte) projectsnapshot.Envelope {
	digest := registryRawDigest(raw)
	return projectsnapshot.Envelope{Snapshot: projectsnapshot.Snapshot{
		SourceManifest: projectsnapshot.SourceManifest{Entries: []projectsnapshot.Entry{{
			Bytes: int64(len(raw)), ContentSHA256: &digest, Kind: "regular", Path: testRegistryPath,
			EntrySHA256: registryRawDigest([]byte("entry")), PathSHA256: registryRawDigest([]byte(testRegistryPath)),
		}}},
	}}
}
