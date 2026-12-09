package ordersynthetic

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
)

//go:embed schema.sql
var fixtureSchema string

var (
	ErrCommandConflict = errors.New("synthetic order command ID already names a different command")
	ErrOrderNotFound   = errors.New("synthetic order not found")
)

type Command struct {
	CommandID       string
	OrderID         string
	ExpectedVersion int64
	Target          Status
}

// Envelope is fixture transport metadata around immutable frozen payload bytes.
// Persisting it in the outbox does not imply delivery or an external effect.
type Envelope struct {
	EventID  string
	OrderID  string
	Sequence int64
	Payload  []byte
}

// Initialize creates the isolated schema and starts each selected order pending.
// It uses only the temporary SQLite connection supplied by the caller.
func Initialize(ctx context.Context, db *sql.DB, orderIDs ...string) error {
	if ctx == nil || db == nil || len(orderIDs) == 0 || len(orderIDs) > 64 {
		return errors.New("invalid synthetic order initialization")
	}
	seen := make(map[string]bool, len(orderIDs))
	for _, id := range orderIDs {
		if !validOrderID(id) || seen[id] {
			return errors.New("invalid or repeated synthetic order ID")
		}
		seen[id] = true
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, fixtureSchema); err != nil {
		return fmt.Errorf("create synthetic order schema: %w", err)
	}
	for _, id := range orderIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO order_fixture_states (order_id, status, version) VALUES (?, ?, 0)`, id, Pending); err != nil {
			return fmt.Errorf("initialize synthetic order: %w", err)
		}
	}
	return tx.Commit()
}

type fixtureOrderQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func ReadOrder(ctx context.Context, db *sql.DB, id string) (OrderState, error) {
	if ctx == nil || db == nil || !validOrderID(id) {
		return OrderState{}, errors.New("invalid synthetic order read")
	}
	order, err := loadFixtureOrder(ctx, db, id)
	if err != nil {
		return OrderState{}, err
	}
	return order.Snapshot(), nil
}

func loadFixtureOrder(ctx context.Context, queryer fixtureOrderQueryer, id string) (Order, error) {
	var status Status
	var version int64
	err := queryer.QueryRowContext(ctx, `SELECT status, version FROM order_fixture_states WHERE order_id = ?`, id).Scan(&status, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrOrderNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("read synthetic order: %w", err)
	}
	return RestoreOrder(id, status, version)
}

// ExecuteOrderCommand publishes nothing externally. The aggregate head, one
// outbox row and the exact replay key are written in a single transaction.
func ExecuteOrderCommand(ctx context.Context, db *sql.DB, cmd Command) (Envelope, error) {
	if ctx == nil || db == nil || !validOrderID(cmd.CommandID) || !validOrderID(cmd.OrderID) {
		return Envelope{}, errors.New("invalid synthetic order command")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Envelope{}, err
	}
	defer tx.Rollback()
	if saved, found, err := replayOrderCommand(ctx, tx, cmd); found || err != nil {
		return saved, err
	}
	value, err := applyFixtureOrderCommand(ctx, tx, cmd)
	if err != nil {
		return Envelope{}, err
	}
	if err := tx.Commit(); err != nil {
		return Envelope{}, fmt.Errorf("commit synthetic order change: %w", err)
	}
	return value, nil
}

func applyFixtureOrderCommand(ctx context.Context, tx *sql.Tx, cmd Command) (Envelope, error) {
	order, err := loadFixtureOrder(ctx, tx, cmd.OrderID)
	if err != nil {
		return Envelope{}, err
	}
	change, err := order.Apply(cmd.ExpectedVersion, cmd.Target)
	if err != nil {
		return Envelope{}, err
	}
	value, err := fixtureOrderEnvelope(change.OrderID, change.Version, change.Status)
	if err != nil {
		return Envelope{}, err
	}
	if err := advanceFixtureOrder(ctx, tx, change); err != nil {
		return Envelope{}, err
	}
	if err := persistFixtureOrderCommand(ctx, tx, cmd, value); err != nil {
		return Envelope{}, err
	}
	return value, nil
}

func advanceFixtureOrder(ctx context.Context, tx *sql.Tx, change Change) error {
	result, err := tx.ExecContext(ctx, `UPDATE order_fixture_states SET status = ?, version = ?
		WHERE order_id = ? AND status = ? AND version = ?`,
		change.Status, change.Version, change.OrderID, change.Previous, change.Version-1)
	if err != nil {
		return fmt.Errorf("advance synthetic order: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return errors.New("synthetic order head did not match the expected revision")
	}
	return nil
}
