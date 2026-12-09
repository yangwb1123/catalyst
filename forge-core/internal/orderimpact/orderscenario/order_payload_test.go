package orderscenario

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	fixture "forgeos/forge-core/internal/orderimpact/testdata/ordersynthetic"
)

const frozenOrderPayloadSHA256 = "41ebc833370e347361c206230e050aaf22eb743387cf0ec4c465ce45192ba7df"

type frozenOrderPayloadSchema struct {
	AdditionalProperties *bool `json:"additionalProperties"`
	Properties           struct {
		OrderID struct {
			Type string `json:"type"`
		} `json:"orderId"`
		Status struct {
			Enum []string `json:"enum"`
		} `json:"status"`
	} `json:"properties"`
	Required []string `json:"required"`
	Type     string   `json:"type"`
}

func TestSyntheticOrderOutboxUsesExactFrozenPayloadVocabulary(t *testing.T) {
	ctx, db := openOrderFixture(t)
	schema := selectedFrozenOrderPayloadSchema(t)
	paid := executeOrderFixture(t, ctx, db, fixture.Command{
		CommandID: "pay-for-schema", OrderID: orderOne, ExpectedVersion: 0, Target: fixture.Paid,
	})
	shipped := executeOrderFixture(t, ctx, db, fixture.Command{
		CommandID: "ship-for-schema", OrderID: orderOne, ExpectedVersion: 1, Target: fixture.Shipped,
	})
	for _, entry := range []fixture.Envelope{paid, shipped} {
		if !matchesPinnedOrderPayload(entry.Payload, schema) {
			t.Fatal("actual outbox bytes do not fit the exact selected synthetic payload schema")
		}
	}
	for _, invalid := range []string{
		`{"orderId":"order-101","status":"unknown"}`,
		`{"orderId":101,"status":"paid"}`,
		`{"orderId":"order-101","status":"paid","version":1}`,
		`{"orderId":"order-101","status":"paid","status":"shipped"}`,
		`{"orderId":"order-101"}`,
	} {
		if matchesPinnedOrderPayload([]byte(invalid), schema) {
			t.Fatalf("admitted incomplete or different synthetic payload: %s", invalid)
		}
	}
}

func selectedFrozenOrderPayloadSchema(t *testing.T) frozenOrderPayloadSchema {
	t.Helper()
	file := filepath.Join("..", "..", "..", "..", "docs", "contracts", "fixtures", "order-event-topology-synthetic", "orders.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Components struct {
			Messages map[string]struct {
				Payload json.RawMessage `json:"payload"`
			} `json:"messages"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	payload := document.Components.Messages["OrderStatusChanged"].Payload
	sum := sha256.Sum256(payload)
	var schema frozenOrderPayloadSchema
	if hex.EncodeToString(sum[:]) != frozenOrderPayloadSHA256 || json.Unmarshal(payload, &schema) != nil ||
		schema.AdditionalProperties == nil || *schema.AdditionalProperties || schema.Type != "object" ||
		schema.Properties.OrderID.Type != "string" || !slices.Equal(schema.Required, []string{"orderId", "status"}) ||
		!slices.Equal(schema.Properties.Status.Enum, []string{"pending", "paid", "shipped"}) {
		t.Fatal("fixture pin requires the exact closed OrderStatusChanged payload schema")
	}
	return schema
}

// This fixture-only check implements the two-field vocabulary frozen above;
// it is not a general JSON Schema validator or deployed compatibility proof.
func matchesPinnedOrderPayload(raw []byte, schema frozenOrderPayloadSchema) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != len(schema.Required) {
		return false
	}
	var orderID, status string
	if len(fields["orderId"]) == 0 || fields["orderId"][0] != '"' ||
		json.Unmarshal(fields["orderId"], &orderID) != nil || json.Unmarshal(fields["status"], &status) != nil ||
		!slices.Contains(schema.Properties.Status.Enum, status) {
		return false
	}
	canonical, err := json.Marshal(fields)
	return err == nil && bytes.Equal(canonical, raw)
}
