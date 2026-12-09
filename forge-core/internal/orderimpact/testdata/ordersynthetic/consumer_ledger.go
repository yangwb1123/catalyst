package ordersynthetic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
)

func isFixtureConsumerRole(role string) bool {
	return role == "payment" || role == "inventory"
}

func expectedConsumerObservation(role string, event Envelope) (ConsumerObservation, error) {
	if !isFixtureConsumerRole(role) {
		return ConsumerObservation{}, ErrConsumerUnregistered
	}
	if !validFixtureOutboxEnvelope(event) {
		return ConsumerObservation{}, ErrConsumerEnvelope
	}
	status := Paid
	if event.Sequence == 2 {
		status = Shipped
	}
	digest := sha256.Sum256(event.Payload)
	return ConsumerObservation{
		Role: role, OrderID: event.OrderID, Sequence: event.Sequence, EventID: event.EventID,
		Status: status, Effect: fixtureConsumerEffect(role, status), PayloadSHA256: hex.EncodeToString(digest[:]),
	}, nil
}

func fixtureConsumerEffect(role string, status Status) string {
	switch {
	case role == "payment" && status == Paid:
		return "payment_noted_paid"
	case role == "payment" && status == Shipped:
		return "payment_noted_shipped"
	case role == "inventory" && status == Paid:
		return "inventory_noted_paid"
	case role == "inventory" && status == Shipped:
		return "inventory_noted_shipped"
	default:
		return ""
	}
}

func duplicateConsumerObservation(ctx context.Context, tx *sql.Tx, want ConsumerObservation, payload []byte) (bool, error) {
	previous := ConsumerObservation{Role: want.Role, OrderID: want.OrderID, Sequence: want.Sequence}
	var original []byte
	err := tx.QueryRowContext(ctx, `SELECT event_id, status, effect, payload, payload_sha256
		FROM order_fixture_consumer_observations WHERE role = ? AND order_id = ? AND sequence = ?`,
		want.Role, want.OrderID, want.Sequence).Scan(&previous.EventID, &previous.Status, &previous.Effect, &original, &previous.PayloadSHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read synthetic consumer dedupe record: %w", err)
	}
	if previous != want || !bytes.Equal(original, payload) {
		return false, ErrConsumerConflict
	}
	return true, nil
}

func appendConsumerObservation(ctx context.Context, tx *sql.Tx, value ConsumerObservation, payload []byte) error {
	var position int64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence), 0) FROM order_fixture_consumer_observations
		WHERE role = ? AND order_id = ?`, value.Role, value.OrderID).Scan(&position)
	if err != nil {
		return fmt.Errorf("read synthetic consumer position: %w", err)
	}
	if value.Sequence != position+1 {
		return ErrConsumerGap
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO order_fixture_consumer_observations
		(role, order_id, sequence, event_id, status, effect, payload, payload_sha256) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		value.Role, value.OrderID, value.Sequence, value.EventID, value.Status, value.Effect, payload, value.PayloadSHA256); err != nil {
		return fmt.Errorf("append synthetic consumer observation: %w", err)
	}
	return nil
}

// ReadConsumerObservations checks the exact stored effect and payload digest
// while reading one role/order history in contiguous sequence order.
func ReadConsumerObservations(ctx context.Context, db *sql.DB, role, id string) ([]ConsumerObservation, error) {
	if !isFixtureConsumerRole(role) {
		return nil, ErrConsumerUnregistered
	}
	if ctx == nil || db == nil || !validOrderID(id) {
		return nil, errors.New("invalid synthetic consumer read")
	}
	rows, err := db.QueryContext(ctx, `SELECT sequence, event_id, status, effect, payload, payload_sha256
		FROM order_fixture_consumer_observations WHERE role = ? AND order_id = ? ORDER BY sequence`, role, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ConsumerObservation{}
	for rows.Next() {
		value := ConsumerObservation{Role: role, OrderID: id}
		var payload []byte
		if err := rows.Scan(&value.Sequence, &value.EventID, &value.Status, &value.Effect, &payload, &value.PayloadSHA256); err != nil {
			return nil, err
		}
		want, err := expectedConsumerObservation(role, Envelope{EventID: value.EventID, OrderID: id, Sequence: value.Sequence, Payload: payload})
		if err != nil || value != want || value.Sequence != int64(len(result)+1) {
			return nil, ErrConsumerConflict
		}
		result = append(result, value)
	}
	return result, rows.Err()
}
