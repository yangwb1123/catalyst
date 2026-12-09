package ordersynthetic

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

type statusChangedPayload struct {
	OrderID string `json:"orderId"`
	Status  Status `json:"status"`
}

func fixtureOrderEnvelope(id string, sequence int64, status Status) (Envelope, error) {
	if !validOrderID(id) || sequence < 1 || !coherentVersion(status, sequence) {
		return Envelope{}, errors.New("invalid synthetic order event")
	}
	payload, err := json.Marshal(statusChangedPayload{OrderID: id, Status: status})
	if err != nil {
		return Envelope{}, err
	}
	return Envelope{EventID: id + ":" + strconv.FormatInt(sequence, 10), OrderID: id, Sequence: sequence, Payload: payload}, nil
}

func persistFixtureOrderCommand(ctx context.Context, tx *sql.Tx, cmd Command, value Envelope) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO order_fixture_outbox (order_id, sequence, event_id, payload)
		VALUES (?, ?, ?, ?)`, value.OrderID, value.Sequence, value.EventID, value.Payload); err != nil {
		return fmt.Errorf("append synthetic order outbox: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO order_fixture_receipts (command_id, order_id, expected_version, target, event_sequence)
		VALUES (?, ?, ?, ?, ?)`, cmd.CommandID, cmd.OrderID, cmd.ExpectedVersion, cmd.Target, value.Sequence); err != nil {
		return fmt.Errorf("retain synthetic order command receipt: %w", err)
	}
	return nil
}

func replayOrderCommand(ctx context.Context, tx *sql.Tx, cmd Command) (Envelope, bool, error) {
	var orderID string
	var expectedVersion, eventSequence int64
	var target Status
	err := tx.QueryRowContext(ctx, `SELECT order_id, expected_version, target, event_sequence
		FROM order_fixture_receipts WHERE command_id = ?`, cmd.CommandID).Scan(&orderID, &expectedVersion, &target, &eventSequence)
	if errors.Is(err, sql.ErrNoRows) {
		return Envelope{}, false, nil
	}
	if err != nil {
		return Envelope{}, false, fmt.Errorf("read synthetic order command receipt: %w", err)
	}
	if orderID != cmd.OrderID || expectedVersion != cmd.ExpectedVersion || target != cmd.Target {
		return Envelope{}, true, ErrCommandConflict
	}
	want, err := fixtureOrderEnvelope(orderID, eventSequence, target)
	if err != nil || eventSequence != expectedVersion+1 {
		return Envelope{}, true, errors.New("synthetic order command receipt does not name its expected event")
	}
	var found Envelope
	found.OrderID, found.Sequence = orderID, eventSequence
	if err := tx.QueryRowContext(ctx, `SELECT event_id, payload FROM order_fixture_outbox
		WHERE order_id = ? AND sequence = ?`, orderID, eventSequence).Scan(&found.EventID, &found.Payload); err != nil {
		return Envelope{}, true, fmt.Errorf("read stored synthetic order event: %w", err)
	}
	if found.EventID != want.EventID || !bytes.Equal(found.Payload, want.Payload) {
		return Envelope{}, true, errors.New("synthetic order command receipt points to a mismatched event")
	}
	return found, true, nil
}

func ReadOutbox(ctx context.Context, db *sql.DB, id string) ([]Envelope, error) {
	if ctx == nil || db == nil || !validOrderID(id) {
		return nil, errors.New("invalid synthetic order outbox read")
	}
	rows, err := db.QueryContext(ctx, `SELECT sequence, event_id, payload FROM order_fixture_outbox WHERE order_id = ? ORDER BY sequence`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Envelope{}
	for rows.Next() {
		value := Envelope{OrderID: id}
		if err := rows.Scan(&value.Sequence, &value.EventID, &value.Payload); err != nil {
			return nil, err
		}
		if value.Sequence != int64(len(result)+1) || !validFixtureOutboxEnvelope(value) {
			return nil, errors.New("synthetic outbox contains a gap or mismatched event")
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func validFixtureOutboxEnvelope(value Envelope) bool {
	for _, status := range []Status{Paid, Shipped} {
		want, err := fixtureOrderEnvelope(value.OrderID, value.Sequence, status)
		if err == nil {
			return value.EventID == want.EventID && bytes.Equal(value.Payload, want.Payload)
		}
	}
	return false
}
