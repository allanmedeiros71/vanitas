Feature: Table structure
  Sub-tabs 2 to 5 of a table tab show its columns, constraints, foreign keys and indexes, read
  from the catalog; D copies the table's DDL.

  Background:
    Given an empty configuration directory
    And a working clipboard
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40

  @R-08 @T-03-10
  Scenario: Columns sub-tab
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I press "2"
    And the table tab finishes loading
    Then the structure grid has the columns "Name, Type, Nullable, Default, PK, Comment"
    And the structure grid has a row with "id" and "✓"
    And the structure grid has the row "email | VARCHAR(120) | no |  |  | "
    And the structure grid has the row "balance | DECIMAL(12,2) | no | 0 |  | "
    And the screen matches the golden file "structure_users_columns"

  @R-08 @T-03-10
  Scenario: Constraints sub-tab
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "orders" from the explorer
    And I press "3"
    And the table tab finishes loading
    Then the structure grid has the columns "Name, Type, Columns, Definition"
    And the structure grid has a row with "CHECK" and "status IN"

  @R-08 @T-03-10
  Scenario: Foreign keys sub-tab
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I press "4"
    And the table tab finishes loading
    Then the structure grid has the columns "Name, Columns, References, On update, On delete"
    And the structure grid has a row with "team_id", "teams(id)" and "SET NULL"

  @R-08 @T-03-10
  Scenario: Indexes sub-tab
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "orders" from the explorer
    And I press "5"
    And the table tab finishes loading
    Then the structure grid has the columns "Name, Columns, Unique, Type"
    And the structure grid has a row with "idx_orders_user_status" and "user_id, status"

  @R-08 @T-03-10
  Scenario: A table without foreign keys says so
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "teams" from the explorer
    And I press "4"
    And the table tab finishes loading
    Then the screen shows "No foreign keys"

  @R-08 @T-03-10
  Scenario: 1 returns to the records
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "teams" from the explorer
    And I press "2"
    And I press "1"
    Then row 1 of the grid shows "Team 1" in column "name"

  @R-08 @R-10 @T-03-10
  Scenario: y copies the structure row as tab-separated text
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I press "2"
    And the table tab finishes loading
    And I press "j"
    And I press "y"
    Then the clipboard contains "team_id\tINTEGER\tyes\t\t\t"
    And the status bar contains "copied row"

  @R-08 @R-10 @T-03-10
  Scenario: D copies the SQLite DDL of the table and its indexes
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I press "D"
    Then the clipboard contains "CREATE TABLE users ("
    And the clipboard contains "CREATE INDEX idx_users_name ON users(name)"
    And the status bar contains "copied DDL of users"

  @R-08 @integration @T-03-10
  Scenario Outline: Structure sub-tabs match the catalog on server databases
    When I connect the TUI to the <server> server as "app" with database "app"
    And I open the table "<table>" from the explorer
    And I press "4"
    And the table tab finishes loading
    Then the structure grid has a row with "user_id", "users(id)" and "CASCADE"
    When I press "5"
    And the table tab finishes loading
    Then the structure grid has a row with "idx_orders_user_status" and "user_id, status"
    When I press "3"
    And the table tab finishes loading
    Then the structure grid has a row with "CHECK" and "status"

    Examples:
      | server     | table         |
      | PostgreSQL | public.orders |
      | MySQL 8    | orders        |
      | MariaDB 11 | orders        |

  @R-08 @integration @T-03-10
  Scenario: PostgreSQL column comments appear in the Columns sub-tab
    Given the PostgreSQL statement "COMMENT ON COLUMN public.users.email IS 'login e-mail'" was run
    When I connect the TUI to the PostgreSQL server as "app" with database "app"
    And I open the table "public.users" from the explorer
    And I press "2"
    And the table tab finishes loading
    Then the structure grid has a row with "email" and "login e-mail"

  @R-08 @integration @T-03-02
  Scenario: PostgreSQL DDL is built from the catalog and recreates the table
    When I ask the PostgreSQL introspector for the DDL of "public.orders"
    Then the DDL contains "CREATE TABLE \"public\".\"orders\" ("
    And the DDL contains "orders_status_check"
    And the DDL contains "FOREIGN KEY"
    And the DDL contains "ON DELETE CASCADE"
    And the DDL contains "CREATE INDEX idx_orders_user_status ON public.orders"
    And running the DDL with "public" replaced by a new schema "scratch" succeeds

  @R-08 @integration @T-03-02
  Scenario Outline: MySQL and MariaDB DDL comes from SHOW CREATE
    When I ask the <server> introspector for the DDL of "app.orders"
    Then the DDL contains "CREATE TABLE `orders`"
    And the DDL contains "orders_status_check"

    Examples:
      | server     |
      | MySQL 8    |
      | MariaDB 11 |

  @R-08 @integration @T-03-02
  Scenario Outline: The DDL of a view
    When I ask the <server> introspector for the DDL of "<view>"
    Then the DDL contains "VIEW"
    And the DDL contains "active_users"

    Examples:
      | server     | view                |
      | PostgreSQL | public.active_users |
      | MySQL 8    | app.active_users    |

  @R-08 @T-03-02
  Scenario: The SQLite DDL of a view
    When I ask the SQLite introspector of "seed.db" for the DDL of "main.active_users"
    Then the DDL contains "CREATE VIEW active_users AS"
