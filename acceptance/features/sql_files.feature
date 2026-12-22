Feature: Open and save .sql files
  Leader o opens a file in a new query tab and leader w saves the buffer to a file.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40
    And a working directory with the file "report.sql" containing "SELECT 1"

  @R-05 @T-05-08
  Scenario: Open a file in a new tab
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "space"
    And I press "o"
    And I type "report.sql"
    And I press "enter"
    And the file operation finishes
    Then the active tab is "report.sql"
    And the editor text is "SELECT 1"
    And the status bar contains "opened report.sql"
    When I press "space"
    And I press "o"
    And I type "report.sql"
    And I press "enter"
    And the file operation finishes
    Then the tab bar shows 1 tabs

  @R-05 @T-05-11
  Scenario: Save a buffer to a new file and again to the same file
    Given a query tab in NORMAL mode holding:
      """
      SELECT 2
      """
    When I press "space"
    And I press "w"
    And I type "new.sql"
    And I press "enter"
    And the file operation finishes
    Then the working file "new.sql" contains "SELECT 2"
    And the active tab is "new.sql"
    And the status bar contains "saved new.sql"
    When I press the keys "A 0 esc"
    And I press "space"
    And I press "w"
    And I press "enter"
    And the file operation finishes
    Then the working file "new.sql" contains "SELECT 20"

  @R-05 @T-05-11
  Scenario Outline: Writing over another file asks first
    Given a query tab in NORMAL mode holding:
      """
      SELECT 2
      """
    When I press "space"
    And I press "w"
    And I type "report.sql"
    And I press "enter"
    And the file operation finishes
    Then the confirm dialog asks "Overwrite report.sql?"
    When I press "<answer>"
    And the file operation finishes
    Then the working file "report.sql" contains "<content>"

    Examples:
      | answer | content  |
      | y      | SELECT 2 |
      | n      | SELECT 1 |

  @R-05 @T-05-11
  Scenario: A file open in another tab is not overwritten
    Given a query tab in NORMAL mode holding:
      """
      SELECT 2
      """
    When I press "space"
    And I press "o"
    And I type "report.sql"
    And I press "enter"
    And the file operation finishes
    And I press "["
    And I press "space"
    And I press "w"
    And I type "report.sql"
    And I press "enter"
    And the file operation finishes
    Then the status bar contains "report.sql is open in another tab"
    And the working file "report.sql" contains "SELECT 1"

  @R-05 @T-05-08
  Scenario Outline: A file that cannot be opened is reported
    Given a working file "binary.sql" that is not UTF-8
    And a working file "big.sql" of 11 MB
    And a working directory folder "folder"
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "space"
    And I press "o"
    And I type "<name>"
    And I press "enter"
    And the file operation finishes
    Then the status bar contains "could not open <name>: <reason>"
    And the tab bar shows 0 tabs

    Examples:
      | name        | reason             |
      | missing.sql | file not found     |
      | binary.sql  | not UTF-8 text     |
      | big.sql     | larger than 10 MB  |
      | folder      | is a directory     |

  @R-05 @T-05-11
  Scenario: Saving never creates directories
    Given a query tab in NORMAL mode holding:
      """
      SELECT 2
      """
    When I press "space"
    And I press "w"
    And I type "nowhere/new.sql"
    And I press "enter"
    And the file operation finishes
    Then the status bar contains "could not save new.sql: directory not found"
    And the editor text is "SELECT 2"

  @R-05 @unix @T-05-11
  Scenario: Saving keeps the mode and the symlink of the file
    Given the working file "report.sql" has mode 0640
    And a working symlink "link.sql" to "report.sql"
    And a query tab in NORMAL mode holding:
      """
      SELECT 3
      """
    When I press "space"
    And I press "w"
    And I type "link.sql"
    And I press "enter"
    And the file operation finishes
    And I press "y"
    And the file operation finishes
    Then the working file "report.sql" contains "SELECT 3"
    And the working file "report.sql" has mode 0640
    And the working file "link.sql" is still a symlink

  @R-05 @R-16 @T-05-10
  Scenario: The tab keeps its file after reopening
    Given a new saved connection "notes" for the SQLite file "seed.db"
    When I start vanitas with "-c notes"
    And the connection finishes
    And I press "space"
    And I press "o"
    And I type "report.sql"
    And I press "enter"
    And the file operation finishes
    And I press "ctrl+q"
    And I start vanitas with "-c notes"
    And the connection finishes
    Then the active tab is "report.sql"
    And the editor text is "SELECT 1"

  @R-05 @R-16 @T-05-10
  Scenario: A state.db from the previous version keeps its buffers
    Given a new saved connection "notes" for the SQLite file "seed.db"
    And a version 1 state.db with the buffer "SELECT 'old'" for "notes"
    When I start vanitas with "-c notes"
    And the connection finishes
    Then the active tab is "query 1"
    And the editor text is "SELECT 'old'"
