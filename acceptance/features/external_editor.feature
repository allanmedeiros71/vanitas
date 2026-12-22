Feature: External editor
  Leader E opens the buffer in the user's own editor and reloads it afterwards.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40

  @R-04 @unix @T-05-09
  Scenario: The edited text comes back as one undo step
    Given an external editor that replaces "1" with "2"
    And a query tab in NORMAL mode holding:
      """
      SELECT 1
      """
    When I press "space"
    And I press "E"
    And the external editor exits
    Then the editor text is "SELECT 2"
    And the status bar contains "buffer reloaded"
    And the temporary file of the external editor is gone
    When I press "u"
    Then the editor text is "SELECT 1"

  @R-04 @unix @T-05-09
  Scenario: An editor that fails leaves the buffer alone
    Given an external editor that replaces "1" with "2" and exits with status 1
    And a query tab in NORMAL mode holding:
      """
      SELECT 1
      """
    When I press "space"
    And I press "E"
    And the external editor exits
    Then the editor text is "SELECT 1"
    And the status bar contains "external editor failed: exit status 1"
    And the temporary file of the external editor is gone

  @R-04 @unix @T-05-09
  Scenario: A result that is not text is kept on disk
    Given an external editor that writes bytes that are not UTF-8
    And a query tab in NORMAL mode holding:
      """
      SELECT 1
      """
    When I press "space"
    And I press "E"
    And the external editor exits
    Then the editor text is "SELECT 1"
    And the status bar contains "could not reload the buffer: not UTF-8 text, kept in"

  @R-04 @R-LGPD @unix @T-05-09
  Scenario: The temporary file is private and stays out of the log
    Given the debug log is enabled
    And an external editor that records the mode of the file and of its directory
    And a query tab in NORMAL mode holding:
      """
      SELECT 'user007@example.test'
      """
    When I press "space"
    And I press "E"
    And the external editor exits
    Then the recorded modes are "0600" and "0700"
    And the status bar contains "buffer unchanged"
    And the debug log does not contain "user007"

  @R-04 @T-05-09
  Scenario Outline: The first configured editor wins
    Given the environment variable "VANITAS_EDITOR" is "<vanitas>"
    And the setting external_editor is "<setting>"
    And the environment variable "EDITOR" is "<editor>"
    And the environment variable "VISUAL" is "<visual>"
    When the external editor command is resolved on "<os>"
    Then the external editor command is "<command>"

    Examples:
      | vanitas | setting     | editor | visual | os      | command     |
      | nvim    | code --wait | nano   | emacs  | linux   | nvim        |
      |         | code --wait | nano   | emacs  | linux   | code --wait |
      |         |             | nano   | emacs  | linux   | nano        |
      |         |             |        | emacs  | darwin  | emacs       |
      |         |             |        |        | linux   | vi          |
      |         |             |        |        | windows | notepad     |
