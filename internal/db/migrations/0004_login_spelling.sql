-- GitHub logins ignore case and a roster is typed by hand, so a roster
-- entry names its account in any capitals. The metric queries compare
-- logins exactly, which needs two things: the cache holds one spelling per
-- account (saveUser keeps it so), and visible_members answers in that
-- spelling.

-- A cache may hold two spellings of an account that changed its capitals.
-- GitHub reports the current one on every fetch, so the row inserted last
-- is the newest.
CREATE TEMP TABLE respelled AS
  SELECT u.login AS old, n.login AS new
  FROM users u
  JOIN users n ON n.rowid = (SELECT MAX(m.rowid) FROM users m
                             WHERE m.login = u.login COLLATE NOCASE)
  WHERE u.login != n.login;

UPDATE pull_requests
  SET author_login = (SELECT new FROM respelled WHERE old = author_login)
  WHERE author_login IN (SELECT old FROM respelled);
UPDATE reviews
  SET author_login = (SELECT new FROM respelled WHERE old = author_login)
  WHERE author_login IN (SELECT old FROM respelled);
UPDATE issue_comments
  SET author_login = (SELECT new FROM respelled WHERE old = author_login)
  WHERE author_login IN (SELECT old FROM respelled);
DELETE FROM users WHERE login IN (SELECT old FROM respelled);
DROP TABLE respelled;

CREATE UNIQUE INDEX idx_users_login_nocase ON users (login COLLATE NOCASE);

-- One row per account on a team, however many times and in whatever
-- capitals the roster lists it; hidden on any of those entries hides it.
-- An account the cache has not seen keeps the roster's spelling.
DROP VIEW visible_members;
CREATE VIEW visible_members AS
  SELECT tm.team_id, COALESCE(u.login, MIN(tm.login)) AS login
  FROM team_members tm
  LEFT JOIN users u ON u.login = tm.login COLLATE NOCASE
  GROUP BY tm.team_id, tm.login COLLATE NOCASE
  HAVING MAX(tm.hidden) = 0
     AND COALESCE(u.login, MIN(tm.login)) NOT IN (SELECT login FROM bot_actors);
