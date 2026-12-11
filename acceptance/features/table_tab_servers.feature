Feature: Table tabs on server databases
  Paging, sorting, counting and the read-only WHERE filter against PostgreSQL, MySQL and
  MariaDB (Docker, -tags integration).

  Background:
    Given an empty configuration directory
    And a settings file containing:
      """
      page_size = 40
      """
    And a terminal of 120x40

  @R-06 @R-11 @integration @T-03-08
  Scenario: PostgreSQL WHERE filter runs in a read-only transaction
    When I connect the TUI to the PostgreSQL server as "app" with database "app"
    And I open the table "public.users" from the explorer
    And I press "/"
    And I type "nextval('invoice_seq') > 0"
    And I press "enter"
    And the table tab finishes loading
    Then the status bar contains "read-only transaction"
    And the PostgreSQL sequence "invoice_seq" was not advanced

  @R-06 @R-11 @integration @T-03-08
  Scenario Outline: MySQL and MariaDB WHERE filter cannot write
    When I connect the TUI to the <server> server as "app" with database "app"
    And I open the table "users" from the explorer
    And I press "/"
    And I type "1=1; DELETE FROM users"
    And I press "enter"
    And the table tab finishes loading
    Then the status bar shows an error
    And the <server> table "users" still has 100 rows

    Examples:
      | server     |
      | MySQL 8    |
      | MariaDB 11 |

  @R-06 @integration @T-03-08
  Scenario Outline: Paging, sorting and counting on a server database
    When I connect the TUI to the <server> server as "app" with database "app"
    And I open the table "<table>" from the explorer
    Then the status bar contains "1–40 of 300"
    When I press "J"
    And the table tab finishes loading
    Then row 1 of the grid shows "300" in column "id"
    When I press ">"
    And the table tab finishes loading
    Then the status bar contains "41–80 of 300"
    And row 1 of the grid shows "260" in column "id"

    Examples:
      | server     | table         |
      | PostgreSQL | public.orders |
      | MySQL 8    | orders        |
      | MariaDB 11 | orders        |
