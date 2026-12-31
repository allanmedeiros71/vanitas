Feature: SQL autocomplete on server databases
  Table and column suggestions from PostgreSQL, MySQL and MariaDB.

  @R-04 @integration @T-05-06
  Scenario Outline: An alias suggests the columns of its table
    Given the <server> seed server
    And a terminal of 120x40
    When I connect the TUI to the <server> server as "vanitas"
    And I press "ctrl+t"
    And I type in the editor:
      """
      SELECT  FROM users u
      """
    And I move the editor cursor to line 1, column 8
    And I type "u."
    And the completion finishes loading
    Then the completion lists "email" as "column"
    And the completion does not list "status"

    Examples:
      | server     |
      | PostgreSQL |
      | MySQL 8    |
      | MariaDB 11 |

  @R-04 @integration @T-05-06
  Scenario: A PostgreSQL schema suggests its tables
    Given the PostgreSQL seed server
    And a terminal of 120x40
    When I connect the TUI to the PostgreSQL server as "vanitas"
    And I press "ctrl+t"
    And I type "SELECT * FROM public."
    And the completion finishes loading
    Then the completion lists "users" as "table"
