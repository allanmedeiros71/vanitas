Feature: Quick search and explorer shortcuts to the editor
  ctrl+p / leader p searches the objects and columns the explorer has loaded; in the explorer,
  s opens a query tab selecting from a table and i inserts its name into the editor.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes

  @R-03 @T-04-10
  Scenario: Quick search finds a loaded table and opens it
    When I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I press "space"
    And I press "p"
    And I type "ordit"
    Then the quick search lists "order_items" first
    When I press "enter"
    Then the active tab is "order_items"

  @R-03 @T-04-10
  Scenario: A column opens its table
    When I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "users"
    And I press "l"
    And the explorer finishes loading
    And I press "ctrl+p"
    And I type "extid"
    Then the quick search lists "external_id  column  users"
    When I press "enter"
    Then the active tab is "users"

  @R-03 @T-04-10
  Scenario: Quick search never loads anything
    When I press "ctrl+p"
    And I type "users"
    Then the quick search shows "No matching objects"
    And the explorer did not load any node

  @R-03 @T-04-10
  Scenario: Nothing to open for a trigger
    When I move the explorer cursor to "triggers (1)"
    And I press "l"
    And the explorer finishes loading
    And I press "ctrl+p"
    And I type "audit"
    And I press "enter"
    Then the status bar contains "nothing to open for trigger"

  @R-03 @R-04 @T-04-10
  Scenario: s opens and runs a SELECT on the table
    When I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "teams"
    And I press "s"
    And the query finishes
    Then the active tab is "query 1"
    And the editor shows "SELECT * FROM teams LIMIT 100"
    And row 1 of the grid shows "Team 1" in column "name"

  @R-03 @R-04 @T-04-10
  Scenario: s quotes a name that needs it
    Given another program creates the table "we ird" in "seed.db"
    When I move the explorer cursor to "tables (5)"
    And I press "R"
    And the explorer finishes loading
    And I move the explorer cursor to "tables (6)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "we ird"
    And I press "s"
    And the query finishes
    Then the editor shows "SELECT * FROM \"we ird\" LIMIT 100"
    And the status bar contains "0 rows"

  @R-03 @R-04 @T-04-10
  Scenario: i inserts the name at the editor cursor
    When I press "ctrl+t"
    And I type in the editor:
      """
      SELECT * FROM 
      """
    And I press "alt+1"
    And I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "orders"
    And I press "i"
    Then the focused panel is "Editor"
    And the editor shows "SELECT * FROM orders"

  @R-03 @T-04-10
  Scenario: i opens a query tab when there is none
    When I move the explorer cursor to "tables (5)"
    And I press "l"
    And the explorer finishes loading
    And I move the explorer cursor to "orders"
    And I press "i"
    Then the active tab is "query 1"
    And the editor shows "orders"

  @R-03 @T-04-10
  Scenario: s and i need a table or a view
    When I move the explorer cursor to "tables (5)"
    And I press "s"
    Then the status bar contains "select a table or view"
