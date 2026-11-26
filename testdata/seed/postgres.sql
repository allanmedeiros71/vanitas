-- Synthetic seed for PostgreSQL. Runs as the app user in database app.
CREATE DATABASE reports OWNER app;
CREATE SCHEMA audit;
CREATE SEQUENCE invoice_seq;

CREATE TABLE teams (
  id integer PRIMARY KEY,
  name varchar(50) NOT NULL UNIQUE
);
CREATE TABLE users (
  id integer PRIMARY KEY,
  team_id integer NULL REFERENCES teams(id) ON DELETE SET NULL,
  email varchar(120) NOT NULL UNIQUE,
  name varchar(80) NOT NULL,
  balance numeric(12,2) NOT NULL DEFAULT 0,
  external_id uuid,
  profile jsonb,
  avatar bytea NULL,
  created_at timestamp NOT NULL
);
CREATE INDEX idx_users_name ON users(name);
CREATE TABLE orders (
  id integer PRIMARY KEY,
  user_id integer NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  total numeric(12,2) NOT NULL,
  status varchar(20) NOT NULL CONSTRAINT orders_status_check CHECK (status IN ('new', 'paid', 'shipped', 'cancelled')),
  created_at timestamp NOT NULL
);
CREATE INDEX idx_orders_user_status ON orders(user_id, status);
CREATE TABLE order_items (
  order_id integer NOT NULL REFERENCES orders(id),
  line_no integer NOT NULL,
  sku varchar(30) NOT NULL,
  qty integer NOT NULL CHECK (qty > 0),
  PRIMARY KEY (order_id, line_no)
);
CREATE TABLE audit.events (
  occurred_at timestamp NOT NULL,
  kind varchar(20) NOT NULL,
  payload text
);

INSERT INTO teams SELECT i, 'Team ' || i FROM generate_series(1, 5) AS i;

INSERT INTO users
SELECT i,
  CASE WHEN i % 7 = 0 THEN NULL ELSE ((i - 1) % 5) + 1 END,
  format('user%s@example.test', lpad(i::text, 3, '0')),
  format('User %s', lpad(i::text, 3, '0')),
  i * 1.25,
  ('00000000-0000-4000-8000-' || lpad(i::text, 12, '0'))::uuid,
  format('{"n": %s, "theme": "dark"}', i)::jsonb,
  CASE WHEN i % 10 = 0 THEN decode(repeat('ab', 1234), 'hex') ELSE NULL END,
  timestamp '2026-01-01 00:00:00' + i * interval '1 minute'
FROM generate_series(1, 100) AS i;

INSERT INTO orders
SELECT i, ((i - 1) % 100) + 1, i * 2.50,
  (ARRAY['new', 'paid', 'shipped', 'cancelled'])[(i % 4) + 1],
  timestamp '2026-02-01 00:00:00' + i * interval '1 hour'
FROM generate_series(1, 300) AS i;

INSERT INTO order_items
SELECT o, l, format('SKU-%s', lpad((o * 10 + l)::text, 5, '0')), l
FROM generate_series(1, 300) AS o, generate_series(1, 2) AS l;

INSERT INTO audit.events
SELECT timestamp '2026-03-01 00:00:00' + n * interval '1 second',
  (ARRAY['login', 'logout', 'view', 'edit'])[(n % 4) + 1],
  'event ' || n
FROM generate_series(1, 10000) AS n;

CREATE VIEW active_users AS SELECT id, email, name FROM users WHERE team_id IS NOT NULL;

CREATE FUNCTION user_count() RETURNS bigint LANGUAGE sql AS 'SELECT COUNT(*) FROM users';

CREATE FUNCTION orders_audit_fn() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO audit.events (occurred_at, kind, payload) VALUES (NEW.created_at, 'order', 'order ' || NEW.id);
  RETURN NEW;
END;
$$;

CREATE TRIGGER orders_audit AFTER INSERT ON orders
  FOR EACH ROW EXECUTE FUNCTION orders_audit_fn();
