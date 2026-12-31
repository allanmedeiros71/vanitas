Feature: SQL formatting
  Leader f formats the selection or the whole buffer without ever changing what the SQL means.

  Background:
    Given an empty configuration directory
    And a copy of the SQLite seed database named "seed.db"
    And a terminal of 120x40

  @R-04 @T-05-07
  Scenario: Leader f formats the buffer as one undo step
    Given a query tab in NORMAL mode holding:
      """
      select u.id,u.name from users u join teams t on t.id=u.team_id where u.id>10 and t.name='and  b' order by u.name;select 1
      """
    When I press "space"
    And I press "f"
    Then the status bar contains "formatted"
    And the editor text is:
      """
      SELECT u.id, u.name
      FROM users u
      JOIN teams t ON t.id = u.team_id
      WHERE u.id > 10
        AND t.name = 'and  b'
      ORDER BY u.name;

      SELECT 1
      """
    When I press "u"
    Then the editor shows "select u.id,u.name from users u"

  @R-04 @T-05-07
  Scenario: Only the selection is formatted
    Given a query tab in NORMAL mode holding:
      """
      select 1 from teams;
      select 2 from teams;
      """
    And I move the editor cursor to line 2, column 1
    When I press "V"
    And I press "space"
    And I press "f"
    Then the editor text is:
      """
      select 1 from teams;
      SELECT 2
      FROM teams;
      """

  @R-04 @T-05-07
  Scenario Outline: Literals, quoted names and comments are kept as written
    Given the SQL dialect "<dialect>"
    When I format the SQL "<sql>"
    Then the formatted SQL is "<formatted>"
    And formatting it again changes nothing

    Examples:
      | dialect  | sql                                     | formatted                                 |
      | sqlite   | select 'from  x' from t                 | SELECT 'from  x'\nFROM t                  |
      | postgres | select "from" from t                    | SELECT "from"\nFROM t                     |
      | mysql    | select `select` from t                  | SELECT `select`\nFROM t                   |
      | postgres | select $$ from  where $$                | SELECT $$ from  where $$                  |
      | sqlite   | select 1 -- from  here                  | SELECT 1 -- from  here                    |
      | sqlite   | select t.order from t                   | SELECT t.order\nFROM t                    |
      | sqlite   | select * from t where a between 1 and 2 | SELECT *\nFROM t\nWHERE a BETWEEN 1 AND 2 |

  @R-04 @T-05-07
  Scenario Outline: Incomplete SQL is left unchanged
    Given a query tab in NORMAL mode holding:
      """
      <sql>
      """
    When I press "space"
    And I press "f"
    Then the status bar contains "<message>"
    And the editor text is "<sql>"

    Examples:
      | sql                       | message                               |
      | select 'abc from t        | cannot format: unterminated string    |
      | select 1 /* from t        | cannot format: unterminated comment   |
      | select count(* from t     | cannot format: unbalanced parentheses |

  @R-04 @T-05-07
  Scenario: Formatting needs a query tab
    When I start vanitas with the path of the SQLite file "seed.db"
    And the connection finishes
    And I press "space"
    And I press "f"
    Then the status bar contains "no query tab"
