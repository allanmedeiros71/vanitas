Feature: Query history
  Every statement run from the editor is recorded per connection (text, time, duration,
  success). The history modal lists, filters, inserts, copies and deletes entries.
  "I run in a query tab" replaces the text of the active query tab (a new one when there is
  none), runs it with ctrl+r and waits for the end; "I run the whole buffer" does the same with
  alt+enter.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a new saved connection "notes" for the SQLite file "seed.db"
    And a working clipboard
    And a terminal of 120x40

  @R-04 @R-LGPD @T-04-09
  Scenario: The history lists the statements run, newest first, with their outcome
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT 1 AS first"
    And I run in a query tab "SELECT * FROM missing_table"
    And I press "ctrl+h"
    Then the modal title is "History — notes"
    And history line 1 shows "✗" and "SELECT * FROM missing_table"
    And history line 2 shows "✓" and "SELECT 1 AS first"

  @R-04 @T-04-09
  Scenario: Running the whole buffer records each statement
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run the whole buffer in a query tab "SELECT 1 AS a; SELECT 2 AS b"
    And I press "ctrl+h"
    Then history line 1 shows "✓" and "SELECT 2 AS b"
    And history line 2 shows "✓" and "SELECT 1 AS a"

  @R-04 @T-04-09
  Scenario: Filter and insert an entry into the editor
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT name FROM teams"
    And I run in a query tab "SELECT total FROM orders"
    And I replace the editor text with:
      """
      -- next
      """
    And I press "ctrl+h"
    And I press "/"
    And I type "teams"
    And I press "enter"
    Then the history shows 1 entry
    When I press "enter"
    Then the modal is closed
    And the editor shows "SELECT name FROM teams"

  @R-04 @T-04-09
  Scenario: y copies an entry
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT name FROM teams"
    And I press "ctrl+h"
    And I press "y"
    Then the clipboard contains "SELECT name FROM teams"
    And the status bar contains "copied query"

  @R-04 @R-LGPD @T-04-09
  Scenario: d deletes one entry and it stays deleted
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT 1 AS keep"
    And I run in a query tab "SELECT 2 AS drop_me"
    And I press "ctrl+h"
    And I press "d"
    Then the history shows 1 entry
    And history line 1 shows "✓" and "SELECT 1 AS keep"
    When I press "esc"
    And I press "ctrl+q"
    And I start vanitas with "-c notes"
    And the connection finishes
    And I press "space"
    And I press "h"
    Then the history shows 1 entry

  @R-04 @R-LGPD @T-04-09
  Scenario: D deletes the whole history of the connection after a confirmation
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT 1"
    And I run in a query tab "SELECT 2"
    And I press "ctrl+h"
    And I press "D"
    Then the confirm dialog asks "Delete all history of notes?"
    When I confirm
    Then the history shows "No history yet"

  @R-LGPD @R-16 @T-04-09
  Scenario: The history keeps only the newest history_limit entries
    Given a settings file containing:
      """
      history_limit = 2
      """
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT 1 AS one"
    And I run in a query tab "SELECT 2 AS two"
    And I run in a query tab "SELECT 3 AS three"
    And I press "ctrl+h"
    Then the history shows 2 entries
    And the history does not show "SELECT 1 AS one"

  @R-LGPD @R-16 @T-04-09
  Scenario: history = false records nothing
    Given a settings file containing:
      """
      history = false
      """
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT 1 AS one"
    And I press "ctrl+h"
    Then the history shows "No history yet"
    And the history shows "History recording is off (settings: history)"

  @R-LGPD @R-16 @T-04-02
  Scenario Outline: Invalid history settings stop startup with the file and line
    Given a settings file containing:
      """
      <setting>
      """
    When I start vanitas with "-c notes"
    Then the exit code is 1
    And the error output contains "settings.toml:1"

    Examples:
      | setting                |
      | history_limit = -1     |
      | history_limit = 100001 |
      | history = "yes"        |

  @R-04 @R-LGPD @T-04-09
  Scenario: History belongs to its connection
    Given a new saved connection "other" for the SQLite file "seed.db"
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT 'notes only'"
    And I press "ctrl+q"
    And I start vanitas with "-c other"
    And the connection finishes
    And I press "ctrl+h"
    Then the history shows "No history yet"

  @R-LGPD @R-01 @T-04-09
  Scenario: Removing a saved connection deletes its history and buffers
    When I start vanitas with "-c notes"
    And the connection finishes
    And I run in a query tab "SELECT 'secret literal'"
    And I press "ctrl+q"
    And I run "connections remove notes"
    And a new saved connection "notes" for the SQLite file "seed.db"
    And I start vanitas with "-c notes"
    And the connection finishes
    Then the tab bar does not show "query 1"
    When I press "space"
    And I press "h"
    Then the history shows "No history yet"
