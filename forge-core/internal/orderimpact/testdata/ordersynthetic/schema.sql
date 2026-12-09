CREATE TABLE order_fixture_states (
    order_id TEXT PRIMARY KEY NOT NULL CHECK (length(order_id) BETWEEN 1 AND 64),
    status TEXT NOT NULL,
    version INTEGER NOT NULL,
    CHECK ((status = 'pending' AND version = 0) OR
           (status = 'paid' AND version = 1) OR
           (status = 'shipped' AND version = 2))
) STRICT;

CREATE TABLE order_fixture_outbox (
    order_id TEXT NOT NULL REFERENCES order_fixture_states(order_id),
    sequence INTEGER NOT NULL CHECK (sequence BETWEEN 1 AND 2),
    event_id TEXT NOT NULL UNIQUE CHECK (event_id = order_id || ':' || sequence),
    payload BLOB NOT NULL CHECK (length(payload) BETWEEN 1 AND 128),
    PRIMARY KEY (order_id, sequence)
) STRICT;

CREATE TABLE order_fixture_receipts (
    command_id TEXT PRIMARY KEY NOT NULL CHECK (length(command_id) BETWEEN 1 AND 64),
    order_id TEXT NOT NULL,
    expected_version INTEGER NOT NULL,
    target TEXT NOT NULL,
    event_sequence INTEGER NOT NULL CHECK (event_sequence = expected_version + 1),
    CHECK ((target = 'paid' AND expected_version = 0) OR
           (target = 'shipped' AND expected_version = 1)),
    FOREIGN KEY (order_id, event_sequence) REFERENCES order_fixture_outbox(order_id, sequence)
) STRICT;

CREATE TRIGGER order_fixture_outbox_immutable_update BEFORE UPDATE ON order_fixture_outbox
BEGIN SELECT RAISE(ABORT, 'synthetic order outbox is append-only'); END;
CREATE TRIGGER order_fixture_outbox_immutable_delete BEFORE DELETE ON order_fixture_outbox
BEGIN SELECT RAISE(ABORT, 'synthetic order outbox is append-only'); END;
CREATE TRIGGER order_fixture_receipts_immutable_update BEFORE UPDATE ON order_fixture_receipts
BEGIN SELECT RAISE(ABORT, 'synthetic order receipts are append-only'); END;
CREATE TRIGGER order_fixture_receipts_immutable_delete BEFORE DELETE ON order_fixture_receipts
BEGIN SELECT RAISE(ABORT, 'synthetic order receipts are append-only'); END;
