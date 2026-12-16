Feature: Schema explorer
  The explorer shows the connected server as a lazy tree (database, schema, groups, objects,
  columns), filters it per keystroke and opens tables and views in tabs.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40

  @R-03 @R-06 @T-03-04
  Scenario: The connected SQLite database is expanded with its groups
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    Then the explorer shows "▾ main"
    And the explorer shows "▸ tables (5)"
    And the explorer shows "▸ views (1)"
    And the explorer shows "▸ triggers (1)"
    And the explorer does not show "functions"
    And the explorer does not show "SQLite 3."

  @R-03 @T-03-04
  Scenario: Expanding a group lists its objects and a table lists its columns with PK and FK marks
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    Then the explorer shows "teams"
    And the explorer shows "order_items"
    When I move the explorer cursor to "users"
    And I press "l"
    And the explorer finishes loading
    Then the explorer shows "id  INTEGER PK"
    And the explorer shows "team_id  INTEGER FK"
    And the explorer shows "email  VARCHAR(120)"
    And the screen matches the golden file "explorer_users_columns"

  @R-03 @T-03-04
  Scenario: Collapsing a node and moving to its parent
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "teams"
    And I press "h"
    Then the explorer cursor is on "tables (5)"
    When I press "h"
    Then the explorer shows "▸ tables (5)"
    And the explorer does not show "teams"

  @R-03 @T-03-05
  Scenario: The filter narrows the loaded tree on each keystroke
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I press "/"
    And I type "ordit"
    Then the explorer shows "Filter: ordit"
    And the explorer shows "order_items"
    And the explorer shows "tables (5)"
    And the explorer does not show "teams"
    And the explorer does not show "orders"

  @R-03 @T-03-05
  Scenario: A filter without matches
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "/"
    And I type "zzzz"
    Then the explorer shows "No matching objects"

  @R-03 @T-03-05
  Scenario: Esc clears the filter
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "/"
    And I type "zzzz"
    And I press "esc"
    Then the explorer does not show "Filter:"
    And the explorer shows "▸ tables (5)"

  @R-03 @T-03-04
  Scenario: R reloads the node under the cursor
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And another program creates the table "audit_log" in "seed.db"
    And I move the explorer cursor to "tables (5)"
    And I press "R"
    And the explorer finishes loading
    Then the explorer shows "tables (6)"

  @R-03 @R-05 @T-03-07
  Scenario: Enter on a table opens its table tab
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "users"
    And I press "enter"
    And the table tab finishes loading
    Then the tab bar shows "users"
    And the screen shows "1 Records  2 Columns  3 Constraints  4 FKs  5 Indexes"

  @R-03 @R-05 @T-03-07
  Scenario: Enter on a view opens its table tab
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I move the explorer cursor to "views (1)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "active_users"
    And I press "enter"
    And the table tab finishes loading
    Then the tab bar shows "active_users"
    And the status bar contains "1–86 of 86"

  @R-03 @R-14 @T-03-05
  Scenario: A schema with 2,000 tables expands in under a second and filters per keystroke
    Given a SQLite database "big.db" with 2000 tables named "t0001" to "t2000"
    When I start vanitas with the path of the SQLite file "big.db"
    And the connection finishes
    And I move the explorer cursor to "tables (2000)"
    And I press "l"
    Then the explorer finishes loading within 1 second
    And the explorer shows "t0001"
    And the explorer does not show "t2000"
    When I press "/"
    And I type "t1999" measuring each keystroke
    Then every keystroke was rendered within 50 milliseconds
    And the explorer shows "t1999"

  @R-03 @integration @T-03-04
  Scenario: PostgreSQL lists every database with the connected one expanded and its schemas
    When I connect the TUI to the PostgreSQL server as "app" with database "app"
    And the explorer finishes loading
    Then the explorer shows "▾ app"
    And the explorer shows "▸ reports"
    And the explorer shows "▸ audit"
    And the explorer shows "▸ public"
    And the explorer does not show "pg_catalog"
    When I move the explorer cursor to "public"
    And I press "l"
    And the explorer finishes loading
    Then the explorer shows "▸ functions (2)"
    And the explorer shows "▸ sequences (1)"

  @R-03 @integration @T-03-04
  Scenario: PostgreSQL loads another database only when it is expanded
    When I connect the TUI to the PostgreSQL server as "app" with database "app"
    And the explorer finishes loading
    And I move the explorer cursor to "reports"
    And I press "l"
    And the explorer finishes loading
    Then the explorer shows "▸ public"

  @R-03 @integration @T-03-04
  Scenario Outline: MySQL and MariaDB skip the schema level
    When I connect the TUI to the <server> server as "app" with database "app"
    And the explorer finishes loading
    Then the explorer shows "▾ app"
    And the explorer shows "▸ reports"
    And the explorer shows "▸ tables (5)"
    And the explorer shows "▸ functions (1)"
    And the explorer does not show "information_schema"

    Examples:
      | server     |
      | MySQL 8    |
      | MariaDB 11 |
