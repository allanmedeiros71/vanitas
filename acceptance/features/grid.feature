Feature: Read-only results grid
  The grid renders only what is visible, with zebra rows, a distinct NULL, truncated values,
  keyboard navigation, a cell view, copy to the clipboard and a client-side filter.

  Background:
    Given an empty configuration directory
    And a working clipboard
    And a settings file containing:
      """
      page_size = 40
      max_column_width = 12
      """
    And a copy of the SQLite seed database named "seed.db"
    And a SQLite database "edge.db" with the table "notes" (id INTEGER PRIMARY KEY, body TEXT) holding:
      | id | body                                               |
      | 1  | <empty string>                                     |
      | 2  | <NULL>                                             |
      | 3  | <ESC>]0;pwned<BEL>                                 |
      | 4  | 日本語のテキスト                                   |
      | 5  | line one<LF>line two                               |
    And a terminal of 120x40

  @R-06 @T-03-09
  Scenario: Zebra rows, NULL, truncation and binary values
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    Then row 7 of the grid shows "NULL" in column "team_id" in the null style
    And row 1 of the grid shows "user001@exa…" in column "email"
    And row 10 of the grid shows "<bytes 1.2 KB>" in column "avatar"
    And the screen matches the golden file "grid_users_zebra"

  @R-06 @T-03-09
  Scenario: Zebra rows can be turned off
    Given a settings file containing:
      """
      page_size = 40
      max_column_width = 12
      zebra = false
      """
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    Then the screen matches the golden file "grid_users_no_zebra"

  @R-06 @T-03-09
  Scenario: The empty string and NULL look different
    When I start vanitas with the path of the SQLite file "edge.db"
    And the connection finishes
    And I open the table "notes" from the explorer
    Then row 1 of the grid shows "" in column "body"
    And row 2 of the grid shows "NULL" in column "body" in the null style

  @R-06 @T-03-09
  Scenario: Control characters in values are shown as visible escapes
    When I start vanitas with the path of the SQLite file "edge.db"
    And the connection finishes
    And I open the table "notes" from the explorer
    Then row 3 of the grid shows "\x1b]0;pwne…" in column "body"
    And row 5 of the grid shows "line one↵li…" in column "body"
    And the output written to the terminal contains no "\x1b]0;pwned"

  @R-06 @R-15 @T-03-09
  Scenario: Wide characters are measured by display width
    When I start vanitas with the path of the SQLite file "edge.db"
    And the connection finishes
    And I open the table "notes" from the explorer
    Then row 4 of the grid shows "日本語のテ…" in column "body"
    And the screen matches the golden file "grid_wide_runes"

  @R-06 @T-03-09
  Scenario: Moving between cells, columns and rows
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I press "l"
    And I press "j"
    Then the current cell is row 2, column "team_id"
    When I press "$"
    Then the current cell is row 2, column "created_at"
    When I press "0"
    Then the current cell is row 2, column "id"
    When I press "w"
    And I press "w"
    Then the current cell is row 2, column "email"
    When I press "b"
    Then the current cell is row 2, column "team_id"
    When I press "G"
    Then the current cell is row 40, column "team_id"
    When I press "g"
    And I press "g"
    Then the current cell is row 1, column "team_id"
    When I press "ctrl+d"
    Then the current cell moved down by half the visible grid rows, column "team_id"
    When I press "ctrl+u"
    Then the current cell is row 1, column "team_id"

  @R-06 @T-03-09
  Scenario: Columns beyond the right edge scroll into view by whole columns
    Given a settings file containing:
      """
      page_size = 40
      max_column_width = 40
      """
    And a terminal of 80x24
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I press "$"
    Then the grid header shows "created_at"
    And the first visible grid column is not "id"

  @R-06 @T-03-09
  Scenario: + and - change the current column width
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I move to the column "email"
    And I press "+"
    And I press "+"
    Then row 1 of the grid shows "user001@example…" in column "email"
    When I press "-"
    Then row 1 of the grid shows "user001@examp…" in column "email"

  @R-06 @T-03-09
  Scenario: The cell view shows the whole value
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I move to the column "profile"
    And I press "v"
    Then the screen shows "profile (TEXT)"
    And the screen shows "{\"n\": 1, \"theme\": \"dark\"}"
    When I press "esc"
    Then the screen does not show "profile (TEXT)"

  @R-06 @T-03-09
  Scenario: Enter opens the cell view and NULL is shown as NULL
    When I start vanitas with the path of the SQLite file "edge.db"
    And the connection finishes
    And I open the table "notes" from the explorer
    And I move to the column "body"
    And I press "j"
    And I press "enter"
    Then the screen shows "body (TEXT)"
    And the cell view shows "NULL" in the null style

  @R-06 @R-10 @T-03-09
  Scenario: y copies the current cell
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I move to the column "email"
    And I press "y"
    Then the clipboard contains "user001@example.test"
    And the status bar contains "copied cell"

  @R-06 @R-10 @T-03-09
  Scenario: Copy falls back to OSC 52 when the system clipboard is unavailable
    Given the system clipboard is unavailable
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I move to the column "email"
    And I press "y"
    Then the terminal received an OSC 52 copy of "user001@example.test"
    And the status bar contains "copied cell"

  @R-06 @T-03-09
  Scenario: Ctrl+F filters the loaded rows on the client
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I press "ctrl+f"
    And I type "user017@example"
    Then the screen shows "Find: user017@example"
    And the status bar contains "1 of 40 rows match"
    And row 1 of the grid shows "17" in column "id"
    When I press "esc"
    Then the status bar contains "1–40 of 100"
    And row 1 of the grid shows "1" in column "id"

  @R-06 @R-LGPD @T-03-09
  Scenario: Browsing and copying never write row values to the debug log
    Given the debug log is enabled
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I open the table "users" from the explorer
    And I press "/"
    And I type "email = 'user017@example.test'"
    And I press "enter"
    And the table tab finishes loading
    And I move to the column "email"
    And I press "y"
    Then the debug log does not contain "user017@example.test"
    And the debug log does not contain "User 017"
