# Seed schema

Synthetic data only. The same objects and data in three dialects: `postgres.sql`, `mysql.sql`
(MySQL 8 and MariaDB 11) and `sqlite.sql`. Credentials in the containers: user `app`, password
`app-Pw-123`, database `app`; a second, empty database `reports` (not in SQLite).

| object | rows | notes |
|---|---|---|
| `teams` | 5 | ids 1..5, name `Team <id>`, unique name |
| `users` | 100 | `team_id` NULL when `id % 7 = 0`; email `user%03d@example.test`; balance `id * 1.25`; json `profile`; 1234-byte `avatar` when `id % 10 = 0`; index `idx_users_name` |
| `orders` | 300 | user `((id-1) % 100) + 1`; total `id * 2.50`; status check `orders_status_check`; index `idx_orders_user_status` |
| `order_items` | 600 | composite PK (order_id, line_no), 2 lines per order |
| `events` | 10000 | no primary key; Postgres: `audit.events` |
| view `active_users` | 86 | users with a team |
| trigger `orders_audit` | | after insert on `orders`, adds an `events` row (created after the load) |
| function `user_count()` | | Postgres and MySQL/MariaDB only |
| sequence `invoice_seq` | | Postgres only, schema `public` |

`users.id = 70` has balance `87.50`.
Use `make dev-db` (ports 55432 Postgres, 53306 MySQL, 53307 MariaDB) for manual testing.
