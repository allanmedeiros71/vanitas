Feature: Query tabs
  A query tab has an SQL editor above a results grid. It runs the statement under the cursor,
  the selection or the whole buffer on its own database session, streams the results and can
  cancel a running query.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes

  @R-05 @R-04 @T-04-05
  Scenario: ctrl+t opens an empty query tab with the editor focused
    When I press "ctrl+t"
    Then the active tab is "query 1"
    And the focused panel is "Editor"
    And the editor shows "-- write SQL, ctrl+enter to run"
    And the results show "No results"
    And the footer contains "ctrl+enter run"

  @R-05 @T-04-05
  Scenario: Leader n opens the next query tab from another panel
    When I press "ctrl+t"
    And I press "alt+1"
    And I press "space"
    And I press "n"
    Then the active tab is "query 2"

  @R-04 @R-06 @T-04-06
  Scenario: ctrl+r runs the statement under the cursor
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT id, name FROM teams ORDER BY id;
      SELECT 42 AS answer;
      """
    And I move the editor cursor to line 1, column 5
    And I press "ctrl+r"
    And the query finishes
    Then the grid header shows "id"
    And row 5 of the grid shows "Team 5" in column "name"
    And the status bar contains "5 rows"

  @R-04 @T-04-06
  Scenario: ctrl+enter runs the selection instead of the statement
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT 1 AS one, 42 AS answer;
      """
    And I select the text "42 AS answer" in the editor
    And I press "ctrl+r"
    And the query finishes
    Then the status bar contains "syntax error"
    When I select the text "SELECT 1 AS one" in the editor
    And I press "ctrl+enter"
    And the query finishes
    Then the grid header shows "one"
    And the grid header does not show "answer"

  @R-04 @T-04-06
  Scenario: Nothing to run on an empty buffer
    When I press "ctrl+t"
    And I press "ctrl+r"
    Then the status bar contains "nothing to run"

  @R-04 @T-04-06
  Scenario: A statement without rows reports the rows affected
    When I press "ctrl+t"
    And I type in the editor:
      """
      UPDATE users SET balance = 0 WHERE id <= 3
      """
    And I press "ctrl+r"
    And the query finishes
    Then the status bar contains "3 rows affected"
    And the results show "3 rows affected"

  @R-04 @T-04-06
  Scenario: A failing statement shows the database error and keeps the previous results
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT 7 AS lucky
      """
    And I press "ctrl+r"
    And the query finishes
    And I replace the editor text with:
      """
      SELEC 2
      """
    And I press "ctrl+r"
    And the query finishes
    Then the status bar contains "syntax error"
    And the grid header shows "lucky"

  @R-04 @R-05 @T-04-07
  Scenario: Running the whole buffer gives one result per row-returning statement and a summary
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT id FROM teams;
      CREATE TABLE notes (id INTEGER);
      INSERT INTO notes VALUES (1), (2);
      SELECT count(*) AS n FROM notes;
      """
    And I press "alt+enter"
    And the query finishes
    Then the results show "1 result 1  2 result 2  3 summary"
    And the results show "2 rows affected"
    And the results show "ran 4 of 4 statements"
    When I press "alt+3"
    And I press "2"
    Then row 1 of the grid shows "2" in column "n"

  @R-04 @T-04-07
  Scenario: Running the whole buffer stops at the first error
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT 1 AS a;
      SELECT * FROM missing_table;
      SELECT 3 AS c;
      """
    And I press "alt+enter"
    And the query finishes
    Then the results show "ran 2 of 3 statements"
    And the results show "no such table: missing_table"
    And the results do not show "3 result"

  @R-04 @T-04-07
  Scenario: Leader a runs the whole buffer from the results panel
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT 1 AS a; SELECT 2 AS b;
      """
    And I press "alt+3"
    And I press "space"
    And I press "a"
    And the query finishes
    Then the results show "1 result 1  2 result 2"

  @R-06 @T-04-07
  Scenario: Results stream one thousand rows at a time
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT * FROM events
      """
    And I press "ctrl+r"
    And the query finishes
    Then the status bar contains "1000+ rows"
    When I press "alt+3"
    And I press "G"
    And the results finish loading
    Then the status bar contains "2000+ rows"

  @R-06 @T-04-07
  Scenario: K and J sort query results on the client
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT id, name FROM teams ORDER BY id
      """
    And I press "ctrl+r"
    And the query finishes
    And I press "alt+3"
    And I press "J"
    Then row 1 of the grid shows "5" in column "id"
    When I press "J"
    Then row 1 of the grid shows "1" in column "id"

  @R-04 @T-04-06
  Scenario: A query tab keeps its session between runs
    When I press "ctrl+t"
    And I type in the editor:
      """
      CREATE TEMP TABLE scratch (x INTEGER)
      """
    And I press "ctrl+r"
    And the query finishes
    And I replace the editor text with:
      """
      SELECT count(*) AS c FROM scratch
      """
    And I press "ctrl+r"
    And the query finishes
    Then row 1 of the grid shows "0" in column "c"

  @R-04 @T-04-06
  Scenario: ctrl+c cancels a running query in less than a second
    When I press "ctrl+t"
    And I type in the editor:
      """
      WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM c) SELECT count(*) FROM c
      """
    And I press "ctrl+r"
    Then the status bar contains "running…"
    When I press "ctrl+r"
    Then the status bar contains "a query is already running"
    When I press "ctrl+c"
    Then the query finishes within 1 second
    And the status bar contains "query cancelled"

  @R-04 @R-05 @T-04-06
  Scenario: Closing a query tab cancels its query and closes its session
    When I press "ctrl+t"
    And I type in the editor:
      """
      WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM c) SELECT count(*) FROM c
      """
    And I press "ctrl+r"
    And I press "alt+3"
    And I press "X"
    Then the query finishes within 1 second
    And the tab's database session is closed

  @R-04 @T-04-05
  Scenario: Undo and redo
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT 1
      """
    And I press "ctrl+z"
    Then the editor does not show "SELECT 1"
    When I press "ctrl+y"
    Then the editor shows "SELECT 1"

  @R-04 @T-04-05
  Scenario: Line numbers, highlight and the matching bracket
    When I press "ctrl+t"
    And I type in the editor:
      """
      -- totals
      SELECT count(*), 'x' AS s
        FROM users WHERE id IN (1, 2);
      """
    And I move the editor cursor to line 3, column 31
    Then the screen matches the golden file "query_tab_highlight"

  @R-04 @R-14 @T-04-05
  Scenario: Typing in a 5,000-line buffer stays responsive
    When I press "ctrl+t"
    And the editor holds a generated buffer of 5000 lines
    And I move the editor cursor to line 2500, column 1
    And I type "SELECT 1 FROM t" measuring each keystroke
    Then every keystroke was rendered within 50 milliseconds

  @R-04 @T-04-06
  Scenario: Control characters in results and buffers are shown escaped
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT char(27) || ']52;c;aGk=' || char(7) AS v
      """
    And I press "ctrl+r"
    And the query finishes
    Then the output written to the terminal contains no "\x1b]52"
    And row 1 of the grid shows "\x1b]52;c;aGk=\x07" in column "v"

  @R-04 @R-05 @R-12 @T-04-02
  Scenario: The leader menu lists the query commands
    When I press "space"
    Then the popup lists "n" with "new query tab"
    And the popup lists "a" with "run buffer"
    And the popup lists "z" with "cancel query"
    And the popup lists "h" with "history"
    And the popup lists "p" with "quick search"
    And the popup lists "m" with "maximize panel"

  @R-04 @R-05 @T-04-05
  Scenario: Leader a without a query tab says so
    When I press "space"
    And I press "a"
    Then the status bar contains "no query tab"
