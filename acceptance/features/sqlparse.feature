Feature: SQL statement parsing
  The editor splits a buffer into statements and finds the statement under the cursor without
  being fooled by strings, quoted identifiers, comments or Postgres dollar quoting. A statement
  is trimmed of the whitespace and comments around it (comments inside it stay). In tables,
  `\n` stands for a line break.

  @R-04 @T-04-01
  Scenario Outline: Semicolons inside literals and comments do not split statements
    Given the SQL dialect "<dialect>"
    When I split the SQL:
      """
      <sql>
      """
    Then the statements are:
      | <first>  |
      | <second> |

    Examples:
      | dialect  | sql                                              | first                    | second          |
      | postgres | SELECT 'a;b'; SELECT 2;                           | SELECT 'a;b'             | SELECT 2        |
      | postgres | SELECT 'it''s; ok'; SELECT 2                      | SELECT 'it''s; ok'       | SELECT 2        |
      | postgres | SELECT "col;x" FROM t; SELECT 2                   | SELECT "col;x" FROM t    | SELECT 2        |
      | mysql    | SELECT `col;x` FROM t; SELECT 2                   | SELECT `col;x` FROM t    | SELECT 2        |
      | mysql    | SELECT 'a\';b'; SELECT 2                          | SELECT 'a\';b'           | SELECT 2        |
      | sqlite   | SELECT 1 /* ; */ + 1; SELECT 2                    | SELECT 1 /* ; */ + 1     | SELECT 2        |
      | sqlite   | SELECT [col;x] FROM t; SELECT 2                   | SELECT [col;x] FROM t    | SELECT 2        |

  @R-04 @T-04-01
  Scenario Outline: Line comments hide semicolons and are trimmed around statements
    Given the SQL dialect "<dialect>"
    When I split the SQL:
      """
      <comment> first; still a comment
      SELECT 1; <comment> second; also a comment
      SELECT 2
      """
    Then the statements are:
      | SELECT 1 |
      | SELECT 2 |

    Examples:
      | dialect  | comment |
      | postgres | --      |
      | mysql    | #       |

  @R-04 @T-04-01
  Scenario: Postgres dollar-quoted bodies keep their semicolons
    Given the SQL dialect "postgres"
    When I split the SQL:
      """
      CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql;
      CREATE FUNCTION g() RETURNS int AS $body$ SELECT 2; SELECT $$x$$; $body$ LANGUAGE sql;
      SELECT f() + g();
      """
    Then there are 3 statements
    And statement 2 is "CREATE FUNCTION g() RETURNS int AS $body$ SELECT 2; SELECT $$x$$; $body$ LANGUAGE sql"

  @R-04 @T-04-01
  Scenario: Empty statements are ignored and the last statement needs no semicolon
    Given the SQL dialect "sqlite"
    When I split the SQL:
      """
      ;; SELECT 1;
      ;
      SELECT 2
      """
    Then the statements are:
      | SELECT 1 |
      | SELECT 2 |

  @R-04 @T-04-01
  Scenario: An unterminated string runs to the end of the buffer
    Given the SQL dialect "postgres"
    When I split the SQL:
      """
      SELECT 1; SELECT 'open; SELECT 3
      """
    Then the statements are:
      | SELECT 1                   |
      | SELECT 'open; SELECT 3     |

  @R-04 @T-04-01
  Scenario Outline: The statement under the cursor
    Given the SQL dialect "postgres"
    And the buffer:
      """
      SELECT id
        FROM teams;

      SELECT 'x;y' AS v; SELECT 3;
      -- only a comment
      """
    When I ask for the statement at line <line>, column <column>
    Then the statement found is "<statement>"

    Examples:
      | line | column | statement                 |
      | 1    | 1      | SELECT id\n  FROM teams   |
      | 2    | 12     | SELECT id\n  FROM teams   |
      | 4    | 10     | SELECT 'x;y' AS v         |
      | 4    | 20     | SELECT 3                  |
      | 4    | 29     | SELECT 3                  |

  @R-04 @T-04-01
  Scenario Outline: Nothing to run on blank or comment-only lines
    Given the SQL dialect "postgres"
    And the buffer:
      """
      SELECT 1;

      -- only a comment
      """
    When I ask for the statement at line <line>, column 1
    Then no statement is found

    Examples:
      | line |
      | 2    |
      | 3    |
