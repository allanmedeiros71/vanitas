Feature: Persisted query buffers
  The query tabs of a connection (content, cursor and order) are kept in state.db and come back
  when the connection is opened again, even after the process is killed.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a new saved connection "notes" for the SQLite file "seed.db"
    And a terminal of 120x40

  @R-05 @R-16 @T-04-08
  Scenario: Query tabs come back after quitting and reopening
    When I start vanitas with "-c notes"
    And the connection finishes
    And I press "ctrl+t"
    And I type in the editor:
      """
      SELECT * FROM teams
      """
    And I press "ctrl+t"
    And I type in the editor:
      """
      SELECT count(*) FROM orders
      """
    And I move the editor cursor to line 1, column 8
    And I press "ctrl+q"
    And I start vanitas with "-c notes"
    And the connection finishes
    Then the tab bar shows "query 1" then "query 2"
    And the active tab is "query 2"
    And the editor shows "SELECT count(*) FROM orders"
    And the editor cursor is at line 1, column 8

  @R-05 @R-16 @unix @T-04-08
  Scenario: kill -TERM keeps the content of the last second
    When I start vanitas as a separate process with "-c notes"
    And the process shows "query"
    And I send "ctrl+t" to the process
    And I send the text "SELECT 'saved before the kill'" to the process
    And I wait 1.2 seconds
    And I send SIGTERM to the process
    Then the process exits within 2 seconds
    When I start vanitas with "-c notes"
    And the connection finishes
    Then the active tab is "query 1"
    And the editor shows "SELECT 'saved before the kill'"

  @R-05 @T-04-08
  Scenario: Closing a query tab forgets its buffer
    When I start vanitas with "-c notes"
    And the connection finishes
    And I press "ctrl+t"
    And I type in the editor:
      """
      SELECT 'to be closed'
      """
    And I press "alt+3"
    And I press "X"
    And I press "ctrl+q"
    And I start vanitas with "-c notes"
    And the connection finishes
    Then the tab bar does not show "query 1"

  @R-05 @R-16 @T-04-08
  Scenario: Buffers belong to their connection
    Given a new saved connection "other" for the SQLite file "seed.db"
    When I start vanitas with "-c notes"
    And the connection finishes
    And I press "ctrl+t"
    And I type in the editor:
      """
      SELECT 'notes only'
      """
    And I press "ctrl+q"
    And I start vanitas with "-c other"
    And the connection finishes
    Then the tab bar does not show "query 1"

  @R-05 @R-16 @T-04-08
  Scenario: A temporary connection keeps its buffers by its target
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "ctrl+t"
    And I type in the editor:
      """
      SELECT 'by path'
      """
    And I press "ctrl+q"
    And I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    Then the editor shows "SELECT 'by path'"

  @R-16 @unix @T-04-08
  Scenario: state.db is private to the user
    When I start vanitas with "-c notes"
    And the connection finishes
    And I press "ctrl+t"
    And I press "ctrl+q"
    Then the file "state.db" in the configuration directory has mode 0600

  @R-16 @T-04-08
  Scenario: A corrupt state.db is reported and left untouched
    Given the file "state.db" in the configuration directory contains "not a database"
    When I start vanitas with "-c notes"
    And the connection finishes
    Then the status bar contains "could not open state.db"
    And I press "ctrl+t"
    And the active tab is "query 1"
    And the file "state.db" in the configuration directory contains "not a database"

  @R-04 @R-LGPD @T-04-08
  Scenario: Query text, buffers and results stay out of the debug log
    Given the debug log is enabled
    When I start vanitas with "-c notes"
    And the connection finishes
    And I press "ctrl+t"
    And I type in the editor:
      """
      SELECT email FROM users WHERE email = 'user007@example.test'
      """
    And I press "ctrl+r"
    And the query finishes
    And I press "ctrl+q"
    Then the debug log does not contain "user007"
    And the debug log does not contain "SELECT email"
