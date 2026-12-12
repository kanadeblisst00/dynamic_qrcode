PRAGMA foreign_keys=ON;
PRAGMA busy_timeout=5000;
PRAGMA journal_mode=WAL;
CREATE TABLE IF NOT EXISTS teams(
 id INTEGER PRIMARY KEY, name TEXT UNIQUE NOT NULL, modules TEXT NOT NULL, quota INTEGER NOT NULL);
INSERT OR IGNORE INTO teams VALUES(1,'默认成员','group,service,channel,short,shop,share,external,frame,collection,codes,assets,api',0);
CREATE TABLE IF NOT EXISTS users(
 id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE COLLATE NOCASE, email TEXT UNIQUE COLLATE NOCASE, hash TEXT NOT NULL,
 admin INTEGER DEFAULT 0, disabled INTEGER DEFAULT 0, team INTEGER REFERENCES teams(id) DEFAULT 1, expires INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS tokens(
 hash TEXT PRIMARY KEY, owner INTEGER REFERENCES users(id) ON DELETE CASCADE, kind TEXT, expires INTEGER, name TEXT DEFAULT '',
 quota INTEGER DEFAULT 0, used INTEGER DEFAULT 0, ip TEXT DEFAULT '');
CREATE INDEX IF NOT EXISTS user_tokens ON tokens(owner,kind);
CREATE TABLE IF NOT EXISTS settings(id INTEGER PRIMARY KEY, data TEXT NOT NULL);
INSERT OR IGNORE INTO settings VALUES(1,'{}');
CREATE TABLE IF NOT EXISTS projects(
 slug TEXT PRIMARY KEY, owner INTEGER REFERENCES users(id) ON DELETE CASCADE, kind TEXT NOT NULL, data TEXT NOT NULL,
 created INTEGER NOT NULL, updated INTEGER NOT NULL, version INTEGER NOT NULL DEFAULT 1, cursor INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS owner_idx ON projects(owner,kind);
CREATE TABLE IF NOT EXISTS hits(
 id INTEGER PRIMARY KEY, slug TEXT REFERENCES projects(slug) ON DELETE CASCADE, target TEXT, day TEXT, hour INTEGER,
 at INTEGER, ip TEXT, device TEXT, app TEXT, campaign TEXT, action TEXT DEFAULT '', receipt TEXT UNIQUE);
CREATE INDEX IF NOT EXISTS stats_idx ON hits(slug, day, ip);
CREATE INDEX IF NOT EXISTS target_idx ON hits(slug,target);
CREATE TABLE IF NOT EXISTS sticky(
 slug TEXT REFERENCES projects(slug) ON DELETE CASCADE, visitor TEXT, target TEXT, expires INTEGER, PRIMARY KEY(slug,visitor));
CREATE TABLE IF NOT EXISTS assets(
 id TEXT PRIMARY KEY, owner INTEGER REFERENCES users(id) ON DELETE CASCADE, name TEXT, mime TEXT, content BLOB);
CREATE TABLE IF NOT EXISTS stock(
 id INTEGER PRIMARY KEY, slug TEXT REFERENCES projects(slug) ON DELETE CASCADE, value TEXT NOT NULL,
 identity TEXT, claimant TEXT, claimed INTEGER, UNIQUE(slug,value));
CREATE INDEX IF NOT EXISTS stock_idx ON stock(slug,identity);

CREATE TABLE IF NOT EXISTS exposures(
 slug TEXT REFERENCES projects(slug) ON DELETE CASCADE,target TEXT,receipt TEXT REFERENCES hits(receipt) ON DELETE CASCADE);
CREATE INDEX IF NOT EXISTS exposures_idx ON exposures(slug,target);
CREATE INDEX IF NOT EXISTS exposure_receipt ON exposures(receipt);
CREATE INDEX IF NOT EXISTS stock_available ON stock(slug,id) WHERE claimant IS NULL;
CREATE INDEX IF NOT EXISTS sticky_expires ON sticky(expires);
