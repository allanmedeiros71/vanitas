Feature: Vim mode in the query editor
  The editor has NORMAL, INSERT and VISUAL modes with the usual motions, operators, counts and
  search. It can be turned off with vim_mode = false.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40
    And a working clipboard

  @R-04 @T-05-03
  Scenario: A new query tab opens in INSERT and esc goes to NORMAL
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "ctrl+t"
    Then the status bar contains "INSERT"
    When I type "SELECT 1"
    And I press "esc"
    Then the status bar contains "NORMAL"
    And the footer contains "enter run"
    And the editor cursor is at line 1, column 8

  @R-04 @T-05-03
  Scenario: A tab opened with text starts in NORMAL
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And the explorer finishes loading
    And I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "teams"
    And I press "s"
    And the query finishes
    And I press "alt+2"
    Then the status bar contains "NORMAL"

  @R-04 @T-05-03
  Scenario Outline: Motions and counts move the cursor
    Given a query tab in NORMAL mode holding:
      """
      SELECT id, name FROM users
        WHERE (id > 10)

      SELECT 2
      """
    And I move the editor cursor to line <line>, column <col>
    When I press the keys "<keys>"
    Then the editor cursor is at line <to line>, column <to col>

    Examples:
      | line | col | keys  | to line | to col |
      | 1    | 1   | l     | 1       | 2      |
      | 1    | 1   | 3 l   | 1       | 4      |
      | 1    | 22  | h     | 1       | 21     |
      | 1    | 1   | j     | 2       | 1      |
      | 1    | 1   | 3 j   | 4       | 1      |
      | 4    | 1   | k     | 3       | 1      |
      | 1    | 1   | w     | 1       | 8      |
      | 1    | 1   | 2 w   | 1       | 10     |
      | 1    | 1   | 2 W   | 1       | 12     |
      | 1    | 22  | b     | 1       | 17     |
      | 1    | 22  | B     | 1       | 17     |
      | 1    | 1   | e     | 1       | 6      |
      | 1    | 1   | 2 E   | 1       | 10     |
      | 2    | 5   | 0     | 2       | 1      |
      | 2    | 17  | ^     | 2       | 3      |
      | 1    | 1   | $     | 1       | 26     |
      | 4    | 1   | g g   | 1       | 1      |
      | 1    | 1   | G     | 4       | 1      |
      | 1    | 1   | 2 G   | 2       | 3      |
      | 1    | 1   | f ,   | 1       | 10     |
      | 1    | 1   | t ,   | 1       | 9      |
      | 1    | 22  | F n   | 1       | 12     |
      | 1    | 22  | T n   | 1       | 13     |
      | 2    | 17  | %     | 2       | 9      |
      | 1    | 1   | }     | 3       | 1      |
      | 4    | 1   | {     | 3       | 1      |

  @R-04 @T-05-03
  Scenario Outline: Operators change the text
    Given a query tab in NORMAL mode holding:
      """
      SELECT id, name FROM users
      """
    And I move the editor cursor to line 1, column <col>
    When I press the keys "<keys>"
    Then the editor text is "<text>"

    Examples:
      | col | keys        | text                                |
      | 8   | d w         | SELECT , name FROM users            |
      | 8   | d 2 w       | SELECT name FROM users              |
      | 8   | d f ,       | SELECT  name FROM users             |
      | 16  | d $         | SELECT id, name                     |
      | 1   | 3 x         | ECT id, name FROM users             |
      | 8   | c w x esc   | SELECT x, name FROM users           |
      | 1   | A ; esc     | SELECT id, name FROM users;         |
      | 9   | I ( esc     | (SELECT id, name FROM users         |
      | 1   | y y p       | SELECT id, name FROM users\nSELECT id, name FROM users |
      | 8   | d w u       | SELECT id, name FROM users          |
      | 8   | d w u ctrl+r | SELECT , name FROM users           |
      | 8   | v e d       | SELECT , name FROM users            |

  @R-04 @T-05-03
  Scenario Outline: Line operators work on whole lines
    Given a query tab in NORMAL mode holding:
      """
      one
      two
      three
      """
    And I move the editor cursor to line <line>, column 1
    When I press the keys "<keys>"
    Then the editor text is "<text>"

    Examples:
      | line | keys      | text                  |
      | 2    | d d       | one\nthree            |
      | 1    | 2 d d     | three                 |
      | 1    | d d p     | two\none\nthree       |
      | 2    | d d P     | one\ntwo\nthree       |
      | 1    | d j       | three                 |
      | 2    | c c x esc | one\nx\nthree         |
      | 1    | o x esc   | one\nx\ntwo\nthree    |
      | 1    | O x esc   | x\none\ntwo\nthree    |
      | 1    | V j d     | three                 |

  @R-04 @T-05-03
  Scenario: One undo takes back a whole INSERT session
    Given a query tab in NORMAL mode holding:
      """
      SELECT 1
      """
    When I press the keys "A"
    And I type " AS a, 2 AS b"
    And I press "esc"
    Then the editor text is "SELECT 1 AS a, 2 AS b"
    When I press "u"
    Then the editor text is "SELECT 1"

  @R-04 @T-05-03
  Scenario: Yank copies to the system clipboard and delete does not
    Given a query tab in NORMAL mode holding:
      """
      first
      second
      """
    And I move the editor cursor to line 1, column 1
    When I press the keys "y y"
    Then the clipboard contains "first"
    And the status bar contains "copied 1 line"
    When I press the keys "j d d"
    Then the clipboard contains "first"
    And the editor text is "first"

  @R-04 @T-05-03
  Scenario: Search jumps to the matches and wraps
    Given a query tab in NORMAL mode holding:
      """
      SELECT id
      FROM teams
      WHERE id = 1
      """
    And I move the editor cursor to line 1, column 1
    When I press "/"
    And I type "id"
    Then the status bar contains "/id"
    When I press "enter"
    Then the editor cursor is at line 1, column 8
    When I press "n"
    Then the editor cursor is at line 3, column 7
    When I press "n"
    Then the editor cursor is at line 1, column 8
    When I press "N"
    Then the editor cursor is at line 3, column 7
    When I press "/"
    And I type "zzz"
    And I press "enter"
    Then the status bar contains "pattern not found: zzz"
    And the editor cursor is at line 3, column 7

  @R-04 @T-05-03
  Scenario: enter runs the statement under the cursor in NORMAL
    Given a query tab in NORMAL mode holding:
      """
      SELECT 41 AS a;
      SELECT 42 AS answer;
      """
    And I move the editor cursor to line 2, column 3
    When I press "enter"
    And the query finishes
    Then row 1 of the grid shows "42" in column "answer"
    And the status bar contains "NORMAL"

  @R-04 @T-05-03
  Scenario: enter runs the VISUAL selection
    Given a query tab in NORMAL mode holding:
      """
      SELECT 1 AS a, 2 AS other
      """
    And I move the editor cursor to line 1, column 1
    When I press the keys "v 1 2 l"
    Then the status bar contains "VISUAL"
    When I press "enter"
    And the query finishes
    Then row 1 of the grid shows "1" in column "a"
    And the results do not show "other"

  @R-04 @R-05 @R-12 @T-05-03
  Scenario: NORMAL gives access to tabs, menu and help, and X closes nothing
    Given a query tab in NORMAL mode holding:
      """
      SELECT 1
      """
    When I press "X"
    Then the active tab is "query 1"
    And the editor text is "SELECT 1"
    When I press "space"
    Then the popup lists "n" with "new query tab"
    When I press "n"
    Then the active tab is "query 2"
    When I press "esc"
    And I press "["
    Then the active tab is "query 1"
    When I press "?"
    Then the help lists "g g" with "first line"

  @R-04 @T-05-03
  Scenario: vim_mode = false keeps the plain editor
    Given a settings file containing:
      """
      vim_mode = false
      """
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "ctrl+t"
    And I type "SELECT 1"
    And I press "esc"
    And I type "x"
    Then the editor text is "SELECT 1x"
    And the status bar does not contain "INSERT"
    And the status bar does not contain "NORMAL"

  @R-04 @T-05-06
  Scenario: Autocomplete works without vim mode
    Given a settings file containing:
      """
      vim_mode = false
      """
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "ctrl+t"
    And I type "SELECT * FROM te"
    And the completion finishes loading
    And I press "tab"
    Then the editor text is "SELECT * FROM teams"

  @R-04 @R-14 @T-05-03
  Scenario: A 5,000-line buffer stays responsive in vim mode
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "ctrl+t"
    And the editor holds a generated buffer of 5000 lines
    And I press "esc"
    And I press the keys "2 5 0 0 G" measuring each keystroke
    And I press the keys "d d p w w b j k n u" measuring each keystroke
    And I press "O"
    And I type "SELECT 1 FROM t" measuring each keystroke
    Then every keystroke was rendered within 50 milliseconds
