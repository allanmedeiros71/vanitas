Feature: SQL autocomplete
  While typing in the editor a popup suggests keywords, functions, schemas, tables and the columns
  of the tables the statement uses, without ever blocking the editor on a query.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "ctrl+t"

  @R-04 @T-05-06
  Scenario: An alias suggests the columns of its table
    When I type in the editor:
      """
      SELECT  FROM users u
      """
    And I move the editor cursor to line 1, column 8
    And I type "u."
    And the completion finishes loading
    Then the completion lists "id" as "column"
    And the completion lists "email" as "column"
    And the completion does not list "status"
    And the completion does not list "SELECT"
    And the footer contains "tab accept"

  @R-04 @T-05-06
  Scenario Outline: The context decides what is suggested
    When I type "<text>"
    And the completion finishes loading
    Then the completion lists "<item>" as "<kind>"
    And the completion does not list "<absent>"

    Examples:
      | text                                       | item    | kind     | absent  |
      | SELECT * FROM or                           | orders  | table    | ORDER   |
      | SELECT * FROM users u JOIN te              | teams   | table    | team_id |
      | SELECT * FROM users u, orders o WHERE o.   | user_id | column   | email   |
      | WITH recent AS (SELECT 1) SELECT * FROM re | recent  | table    | RELEASE |
      | SELECT * FROM users wh                     | where   | keyword  | teams   |
      | SELECT COU                                 | COUNT   | function | teams   |

  @R-04 @T-05-06
  Scenario: A prefix without a qualifier suggests the columns of the statement's tables
    When I type in the editor:
      """
      SELECT  FROM orders
      """
    And I move the editor cursor to line 1, column 8
    And I type "st"
    And the completion finishes loading
    Then the completion lists "status" as "column"
    And the completion does not list "email"

  @R-04 @T-05-06
  Scenario: tab accepts, ctrl+n and ctrl+p move
    When I type "SELECT * FROM or"
    And the completion finishes loading
    Then the selected completion is "order_items"
    When I press "ctrl+n"
    Then the selected completion is "orders"
    When I press "ctrl+p"
    Then the selected completion is "order_items"
    When I press "ctrl+n"
    And I press "tab"
    Then the editor text is "SELECT * FROM orders"
    And the completion is closed

  @R-04 @T-05-06
  Scenario: The first esc closes the popup and the second leaves INSERT
    When I type "SELECT * FROM or"
    And the completion finishes loading
    And I press "esc"
    Then the completion is closed
    And the status bar contains "INSERT"
    When I press "esc"
    Then the status bar contains "NORMAL"

  @R-04 @T-05-06
  Scenario Outline: Nothing is suggested inside strings and comments
    When I type "<text>"
    Then the completion is closed

    Examples:
      | text                 |
      | SELECT 'se           |
      | SELECT 1 -- se       |
      | SELECT 1 /* se       |

  @R-04 @T-05-06
  Scenario: A name that needs quotes is inserted quoted
    Given another program creates the table "we ird" in "seed.db"
    When I press "alt+1"
    And I press "R"
    And the explorer finishes loading
    And I press "alt+2"
    And I type "SELECT * FROM we"
    And the completion finishes loading
    And I press "tab"
    Then the editor text is "SELECT * FROM \"we ird\""

  @R-04 @R-03 @T-05-06
  Scenario: Completion loads do not change the explorer or the quick search
    When I type "SELECT * FROM users WHERE em"
    And the completion finishes loading
    Then the completion lists "email" as "column"
    And the explorer does not show "email"
    When I press "esc"
    And I press "ctrl+p"
    And I type "email"
    Then the quick search shows "No matching objects"

  @R-04 @T-05-06
  Scenario: Typing continues while the columns are loading
    Given the metadata of "users" takes 5 seconds to load
    When I type "SELECT * FROM users WHERE em" measuring each keystroke
    Then every keystroke was rendered within 50 milliseconds
    And the editor text is "SELECT * FROM users WHERE em"
