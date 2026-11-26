-- Synthetic seed for SQLite. Same objects and data as postgres.sql and mysql.sql.
CREATE TABLE teams (
  id INTEGER PRIMARY KEY,
  name VARCHAR(50) NOT NULL UNIQUE
);
CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  team_id INTEGER NULL REFERENCES teams(id) ON DELETE SET NULL,
  email VARCHAR(120) NOT NULL UNIQUE,
  name VARCHAR(80) NOT NULL,
  balance DECIMAL(12,2) NOT NULL DEFAULT 0,
  external_id TEXT,
  profile TEXT,
  avatar BLOB NULL,
  created_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_users_name ON users(name);
CREATE TABLE orders (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  total DECIMAL(12,2) NOT NULL,
  status VARCHAR(20) NOT NULL CONSTRAINT orders_status_check CHECK (status IN ('new', 'paid', 'shipped', 'cancelled')),
  created_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_orders_user_status ON orders(user_id, status);
CREATE TABLE order_items (
  order_id INTEGER NOT NULL REFERENCES orders(id),
  line_no INTEGER NOT NULL,
  sku VARCHAR(30) NOT NULL,
  qty INTEGER NOT NULL CHECK (qty > 0),
  PRIMARY KEY (order_id, line_no)
);
CREATE TABLE events (
  occurred_at TIMESTAMP NOT NULL,
  kind VARCHAR(20) NOT NULL,
  payload TEXT
);

INSERT INTO teams
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5)
SELECT i, 'Team ' || i FROM n;

INSERT INTO users
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 100)
SELECT i,
  CASE WHEN i % 7 = 0 THEN NULL ELSE ((i - 1) % 5) + 1 END,
  printf('user%03d@example.test', i),
  printf('User %03d', i),
  i * 1.25,
  printf('00000000-0000-4000-8000-%012d', i),
  printf('{"n": %d, "theme": "dark"}', i),
  CASE WHEN i % 10 = 0 THEN unhex(replace(hex(zeroblob(1234)), '00', 'AB')) ELSE NULL END,
  datetime('2026-01-01 00:00:00', '+' || i || ' minutes')
FROM n;

INSERT INTO orders
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 300)
SELECT i, ((i - 1) % 100) + 1, i * 2.50,
  CASE i % 4 WHEN 0 THEN 'new' WHEN 1 THEN 'paid' WHEN 2 THEN 'shipped' ELSE 'cancelled' END,
  datetime('2026-02-01 00:00:00', '+' || i || ' hours')
FROM n;

INSERT INTO order_items
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 300)
SELECT n.i, l.line_no, printf('SKU-%05d', n.i * 10 + l.line_no), l.line_no
FROM n JOIN (SELECT 1 AS line_no UNION ALL SELECT 2) l;

INSERT INTO events
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10000)
SELECT datetime('2026-03-01 00:00:00', '+' || i || ' seconds'),
  CASE i % 4 WHEN 0 THEN 'login' WHEN 1 THEN 'logout' WHEN 2 THEN 'view' ELSE 'edit' END,
  'event ' || i
FROM n;

CREATE VIEW active_users AS SELECT id, email, name FROM users WHERE team_id IS NOT NULL;

CREATE TRIGGER orders_audit AFTER INSERT ON orders
BEGIN
  INSERT INTO events (occurred_at, kind, payload) VALUES (NEW.created_at, 'order', 'order ' || NEW.id);
END;
