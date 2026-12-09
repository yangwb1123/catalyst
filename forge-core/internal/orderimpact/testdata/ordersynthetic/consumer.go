package ordersynthetic

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
)

//go:embed consumer_schema.sql
var consumerFixtureSchema string

var (
	ErrConsumerUnregistered = errors.New("synthetic order consumer is not registered")
	ErrConsumerGap          = errors.New("synthetic order consumer event sequence has a gap")
	ErrConsumerConflict     = errors.New("synthetic order consumer observation conflicts with the event")
	ErrConsumerEnvelope     = errors.New("invalid synthetic order consumer envelope")
)

// ConsumerObservation is a fixture effect, not a charge, stock reservation,
// broker delivery receipt, authorization, or fact about a deployed consumer.
type ConsumerObservation struct {
	Role          string
	OrderID       string
	Sequence      int64
	EventID       string
	Status        Status
	Effect        string
	PayloadSHA256 string
}

// InitializeConsumers creates the isolated observation ledger. The caller
// supplies the temporary SQLite connection; this fixture does not open a DB.
func InitializeConsumers(ctx context.Context, db *sql.DB) error {
	if ctx == nil || db == nil {
		return errors.New("invalid synthetic consumer initialization")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, consumerFixtureSchema); err != nil {
		return fmt.Errorf("create synthetic consumer schema: %w", err)
	}
	return tx.Commit()
}

// DeliverOrderEvent records one local observation. The source of the supplied
// bytes is the caller's responsibility; this function does not verify a broker
// or authenticate the publisher. Role identity is a closed fixture selector.
func DeliverOrderEvent(ctx context.Context, db *sql.DB, role string, event Envelope) (string, error) {
	if ctx == nil || db == nil {
		return "", errors.New("invalid synthetic consumer transaction")
	}
	observation, err := expectedConsumerObservation(role, event)
	if err != nil {
		return "", err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if duplicate, err := duplicateConsumerObservation(ctx, tx, observation, event.Payload); err != nil {
		return "", err
	} else if duplicate {
		return "duplicate", nil
	}
	if err := appendConsumerObservation(ctx, tx, observation, event.Payload); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit synthetic consumer observation: %w", err)
	}
	return "applied", nil
}
