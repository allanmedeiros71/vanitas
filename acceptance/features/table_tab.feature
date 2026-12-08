Feature: Table tabs
  A table tab reads its table page by page from the server, with a WHERE filter, a sort and a
  row count, always inside a read-only transaction.

  Background:
    Given an empty configuration directory
    And a settings file containing:
      """
      page_size = 40
      """
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes

  @R-05 @R-06 @T-03-07
  Scenario: Opening a table shows its first page with an exact count
    When I open the table "users" from the explorer
    Then the status bar contains "1–40 of 100"
    And row 1 of the grid shows "1" in column "id"
    And row 40 of the grid shows "40" in column "id"

  @R-06 @T-03-08
  Scenario: Next and previous page
    When I open the table "users" from the explorer
    And I press ">"
    And the table tab finishes loading
    Then the status bar contains "41–80 of 100"
    And row 1 of the grid shows "41" in column "id"
    When I press ">"
    And the table tab finishes loading
    Then the status bar contains "81–100 of 100"
    When I press "<"
    And the table tab finishes loading
    Then the status bar contains "41–80 of 100"

  @R-06 @T-03-08
  Scenario: No page beyond the last one or before the first one
    When I open the table "teams" from the explorer
    And I press ">"
    Then the status bar contains "1–5 of 5"
    And the status bar contains "last page"
    When I press "<"
    Then the status bar contains "first page"

  @R-06 @T-03-08
  Scenario: A large catalog estimate is shown instead of counting
    Given the SQLite statistics of "seed.db" say "events" has 4300000 rows
    When I open the table "events" from the explorer
    Then the status bar contains "1–40 of ~4.3M"

  @R-06 @T-03-08
  Scenario: # counts the rows exactly on demand
    Given the SQLite statistics of "seed.db" say "events" has 4300000 rows
    When I open the table "events" from the explorer
    And I press "#"
    And the row count finishes
    Then the status bar contains "1–40 of 10000"

  @R-06 @T-03-08
  Scenario: A WHERE filter reloads from the server
    When I open the table "users" from the explorer
    And I press "/"
    And I type "team_id = 2"
    And I press "enter"
    And the table tab finishes loading
    Then the status bar contains "1–17 of 17"
    And the status bar contains "where: team_id = 2"
    And row 1 of the grid shows "2" in column "id"

  @R-06 @T-03-08
  Scenario: A WHERE filter overrides the catalog estimate with an exact count
    Given the SQLite statistics of "seed.db" say "events" has 4300000 rows
    When I open the table "events" from the explorer
    And I press "/"
    And I type "kind = 'login'"
    And I press "enter"
    And the table tab finishes loading
    And the row count finishes
    Then the status bar contains "1–40 of 2500"

  @R-06 @T-03-08
  Scenario: An invalid WHERE shows the database error and keeps the input open
    When I open the table "users" from the explorer
    And I press "/"
    And I type "nosuchcol = 1"
    And I press "enter"
    And the table tab finishes loading
    Then the status bar contains "no such column: nosuchcol"
    And the screen shows "WHERE nosuchcol = 1"
    And the status bar does not contain "where:"

  @R-06 @T-03-08
  Scenario: Esc on an empty WHERE input removes the filter
    When I open the table "users" from the explorer
    And I press "/"
    And I type "team_id = 2"
    And I press "enter"
    And the table tab finishes loading
    And I press "/"
    And I clear the input
    And I press "esc"
    And the table tab finishes loading
    Then the status bar contains "1–40 of 100"
    And the status bar does not contain "where:"

  @R-06 @R-11 @T-03-08
  Scenario: A WHERE filter cannot write to the database
    When I open the table "users" from the explorer
    And I press "/"
    And I type "1=1; DELETE FROM users"
    And I press "enter"
    And the table tab finishes loading
    Then the status bar shows an error
    And the SQLite file "seed.db" still has 100 rows in "users"

  @R-06 @T-03-08
  Scenario: K and J sort by the current column on the server, the same key again removes it
    When I open the table "users" from the explorer
    And I press "J"
    And the table tab finishes loading
    Then the status bar contains "sort: id desc"
    And row 1 of the grid shows "100" in column "id"
    When I press "J"
    And the table tab finishes loading
    Then the status bar does not contain "sort:"
    And row 1 of the grid shows "1" in column "id"

  @R-06 @T-03-08
  Scenario: Sorting another column replaces the sort and keeps the WHERE filter
    When I open the table "users" from the explorer
    And I press "/"
    And I type "team_id = 2"
    And I press "enter"
    And the table tab finishes loading
    And I press "J"
    And the table tab finishes loading
    And I move to the column "name"
    And I press "K"
    And the table tab finishes loading
    Then the status bar contains "sort: name asc"
    And the status bar contains "where: team_id = 2"
    And row 1 of the grid shows "User 002" in column "name"

  @R-06 @T-03-08
  Scenario: Sorting a column whose name needs quoting
    Given the SQLite file "seed.db" has a table "odd" with the column 'we"ird' holding 3, 1, 2
    When I open the table "odd" from the explorer
    And I press "K"
    And the table tab finishes loading
    Then row 1 of the grid shows "1" in column 'we"ird'

  @R-05 @T-03-07
  Scenario: Reopening an open table focuses its tab
    When I open the table "users" from the explorer
    And I open the table "orders" from the explorer
    And I open the table "users" from the explorer
    Then the tab bar shows 2 tabs
    And the active tab is "users"

  @R-05 @T-03-07
  Scenario: Switching and closing tabs
    When I open the table "teams" from the explorer
    And I open the table "users" from the explorer
    And I open the table "orders" from the explorer
    And I focus the main area
    And I press "["
    Then the active tab is "users"
    When I press "{"
    Then the active tab is "teams"
    When I press "}"
    Then the active tab is "orders"
    When I press "X"
    Then the tab bar shows 2 tabs
    And the active tab is "users"

  @R-05 @T-03-07
  Scenario: Closing the last tab brings back the empty workspace
    When I open the table "teams" from the explorer
    And I focus the main area
    And I press "X"
    Then the screen shows "No tabs open"

  @R-05 @R-01 @T-03-07
  Scenario: Disconnecting closes every table tab
    When I open the table "teams" from the explorer
    And I press "space"
    And I press "x"
    And the disconnection finishes
    Then the screen shows "No tabs open"
