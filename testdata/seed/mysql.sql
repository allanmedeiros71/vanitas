-- Synthetic seed for MySQL 8 and MariaDB 11 (same file). No DELIMITER needed.
CREATE DATABASE reports;
GRANT ALL ON reports.* TO 'app'@'%';
USE app;

CREATE TABLE teams (
  id int PRIMARY KEY,
  name varchar(50) NOT NULL UNIQUE
);
CREATE TABLE users (
  id int PRIMARY KEY,
  team_id int NULL,
  email varchar(120) NOT NULL UNIQUE,
  name varchar(80) NOT NULL,
  balance decimal(12,2) NOT NULL DEFAULT 0,
  external_id char(36),
  profile json,
  avatar blob NULL,
  created_at datetime NOT NULL,
  FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE SET NULL
);
CREATE INDEX idx_users_name ON users(name);
CREATE TABLE orders (
  id int PRIMARY KEY,
  user_id int NOT NULL,
  total decimal(12,2) NOT NULL,
  status varchar(20) NOT NULL,
  created_at datetime NOT NULL,
  CONSTRAINT orders_status_check CHECK (status IN ('new', 'paid', 'shipped', 'cancelled')),
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX idx_orders_user_status ON orders(user_id, status);
CREATE TABLE order_items (
  order_id int NOT NULL,
  line_no int NOT NULL,
  sku varchar(30) NOT NULL,
  qty int NOT NULL CHECK (qty > 0),
  PRIMARY KEY (order_id, line_no),
  FOREIGN KEY (order_id) REFERENCES orders(id)
);
CREATE TABLE events (
  occurred_at datetime NOT NULL,
  kind varchar(20) NOT NULL,
  payload text
);

-- Row generation helpers (no recursive CTE: its depth limits differ); dropped below.
CREATE TABLE digits (d int PRIMARY KEY);
INSERT INTO digits VALUES (0), (1), (2), (3), (4), (5), (6), (7), (8), (9);
CREATE VIEW seq AS
  SELECT a.d + 10 * b.d + 100 * c.d + 1000 * e.d + 1 AS n
  FROM digits a, digits b, digits c, digits e;

INSERT INTO teams SELECT n, CONCAT('Team ', n) FROM seq WHERE n <= 5;

INSERT INTO users
SELECT n,
  CASE WHEN n % 7 = 0 THEN NULL ELSE ((n - 1) % 5) + 1 END,
  CONCAT('user', LPAD(n, 3, '0'), '@example.test'),
  CONCAT('User ', LPAD(n, 3, '0')),
  n * 1.25,
  CONCAT('00000000-0000-4000-8000-', LPAD(n, 12, '0')),
  CONCAT('{"n": ', n, ', "theme": "dark"}'),
  CASE WHEN n % 10 = 0 THEN REPEAT(UNHEX('AB'), 1234) ELSE NULL END,
  TIMESTAMPADD(MINUTE, n, '2026-01-01 00:00:00')
FROM seq WHERE n <= 100;

INSERT INTO orders
SELECT n, ((n - 1) % 100) + 1, n * 2.50,
  ELT((n % 4) + 1, 'new', 'paid', 'shipped', 'cancelled'),
  TIMESTAMPADD(HOUR, n, '2026-02-01 00:00:00')
FROM seq WHERE n <= 300;

INSERT INTO order_items
SELECT s.n, l.d, CONCAT('SKU-', LPAD(s.n * 10 + l.d, 5, '0')), l.d
FROM seq s JOIN digits l ON l.d IN (1, 2) WHERE s.n <= 300;

INSERT INTO events
SELECT TIMESTAMPADD(SECOND, n, '2026-03-01 00:00:00'),
  ELT((n % 4) + 1, 'login', 'logout', 'view', 'edit'),
  CONCAT('event ', n)
FROM seq;

DROP VIEW seq;
DROP TABLE digits;

CREATE VIEW active_users AS SELECT id, email, name FROM users WHERE team_id IS NOT NULL;

CREATE FUNCTION user_count() RETURNS BIGINT READS SQL DATA RETURN (SELECT COUNT(*) FROM users);

CREATE TRIGGER orders_audit AFTER INSERT ON orders FOR EACH ROW
  INSERT INTO events (occurred_at, kind, payload) VALUES (NEW.created_at, 'order', CONCAT('order ', NEW.id));
