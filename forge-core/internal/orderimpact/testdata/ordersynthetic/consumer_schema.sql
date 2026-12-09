CREATE TABLE order_fixture_consumer_observations (
    role TEXT NOT NULL CHECK (role IN ('payment', 'inventory')),
    order_id TEXT NOT NULL CHECK (length(order_id) BETWEEN 1 AND 64),
    sequence INTEGER NOT NULL CHECK (sequence BETWEEN 1 AND 2),
    event_id TEXT NOT NULL CHECK (event_id = order_id || ':' || sequence),
    status TEXT NOT NULL,
    effect TEXT NOT NULL CHECK (effect = role || '_noted_' || status),
    payload BLOB NOT NULL CHECK (length(payload) BETWEEN 1 AND 128),
    payload_sha256 TEXT NOT NULL CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^a-f0-9]*'),
    CHECK ((sequence = 1 AND status = 'paid') OR (sequence = 2 AND status = 'shipped')),
    PRIMARY KEY (role, order_id, sequence),
    UNIQUE (role, event_id)
) STRICT;

CREATE TRIGGER order_fixture_consumer_no_update BEFORE UPDATE ON order_fixture_consumer_observations
BEGIN SELECT RAISE(ABORT, 'synthetic consumer observations are append-only'); END;

CREATE TRIGGER order_fixture_consumer_no_delete BEFORE DELETE ON order_fixture_consumer_observations
BEGIN SELECT RAISE(ABORT, 'synthetic consumer observations are append-only'); END;

-- Reject REPLACE as well as explicit updates and deletes. A first observation
-- must be position 1 and the only further observation is its successor.
CREATE TRIGGER order_fixture_consumer_next_position BEFORE INSERT ON order_fixture_consumer_observations
WHEN NEW.sequence != 1 + COALESCE((SELECT MAX(sequence) FROM order_fixture_consumer_observations
    WHERE role = NEW.role AND order_id = NEW.order_id), 0)
BEGIN SELECT RAISE(ABORT, 'synthetic consumer append must use the next position'); END;
