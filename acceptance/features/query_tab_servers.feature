Feature: Query tabs on server databases
  Running, cancelling and read-only sessions of query tabs against PostgreSQL, MySQL and MariaDB.

  @R-04 @R-06 @integration @T-04-06
  Scenario Outline: Run a statement and stream its rows on a server database
    Given the <server> seed server
    And a terminal of 120x40
    When I connect the TUI to the <server> server as "vanitas"
    And I press "ctrl+t"
    And I type in the editor:
      """
      SELECT id, email FROM users ORDER BY id
      """
    And I press "ctrl+r"
    And the query finishes
    Then row 7 of the grid shows "user007@example.test" in column "email"
    And the status bar contains "100 rows"

    Examples:
      | server     |
      | PostgreSQL |
      | MySQL 8    |
      | MariaDB 11 |

  @R-04 @integration @T-04-06
  Scenario Outline: Cancelling a sleeping query returns control in less than a second
    Given the <server> seed server
    And a terminal of 120x40
    When I connect the TUI to the <server> server as "vanitas"
    And I press "ctrl+t"
    And I type in the editor:
      """
      <sleep>
      """
    And I press "ctrl+r"
    And I wait 0.5 seconds
    And I press "ctrl+c"
    Then the query finishes within 1 second
    And the status bar contains "query cancelled"
    And the server has no running "<sleep>" query within 2 seconds

    Examples:
      | server     | sleep                 |
      | PostgreSQL | SELECT pg_sleep(30)   |
      | MySQL 8    | SELECT SLEEP(30)      |
      | MariaDB 11 | SELECT SLEEP(30)      |

  @R-04 @R-11 @integration @T-04-06
  Scenario Outline: The editor cannot write on a read-only connection
    Given the <server> seed server
    And a terminal of 120x40
    When I connect the TUI read-only to the <server> server as "vanitas"
    And I press "ctrl+t"
    And I type in the editor:
      """
      DELETE FROM order_items
      """
    And I press "ctrl+r"
    And the query finishes
    Then the status bar contains "<message>"
    And the <server> table "order_items" still has its seed rows

    Examples:
      | server     | message      |
      | PostgreSQL | read-only    |
      | MySQL 8    | READ ONLY    |
      | MariaDB 11 | READ ONLY    |

  @R-04 @integration @T-04-06
  Scenario: A PostgreSQL query tab keeps its session settings between runs
    Given the PostgreSQL seed server
    And a terminal of 120x40
    When I connect the TUI to the PostgreSQL server as "vanitas"
    And I press "ctrl+t"
    And I type in the editor:
      """
      SET application_name = 'vanitas-tab'
      """
    And I press "ctrl+r"
    And the query finishes
    And I replace the editor text with:
      """
      SELECT current_setting('application_name') AS app
      """
    And I press "ctrl+r"
    And the query finishes
    Then row 1 of the grid shows "vanitas-tab" in column "app"

  @R-04 @R-11 @T-04-06
  Scenario: A read-only SQLite file refuses writes from the editor
    Given a copy of the SQLite seed database named "seed.db"
    And a new saved connection "ro" for the SQLite file "seed.db" marked read-only
    And a terminal of 120x40
    When I start vanitas with "-c ro"
    And the connection finishes
    And I press "ctrl+t"
    And I type in the editor:
      """
      DELETE FROM teams
      """
    And I press "ctrl+r"
    And the query finishes
    Then the status bar contains "readonly"
