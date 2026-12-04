-- schema.sql: esquema de pizarra-turso (Turso / libSQL, SQLite).
-- Fechas en UTC como texto ISO (datetime('now')). Sin BM25:
-- la búsqueda es LIKE; FTS5 queda como pendiente.
-- Los ids son INTEGER PRIMARY KEY AUTOINCREMENT: únicos en toda
-- la base, no solo dentro de un tablero. Las notas guardan
-- board_id, nunca el nombre del tablero, así renombrar un tablero
-- no rompe referencias. Pizarra y chat son cosas separadas, en
-- tablas separadas, unidas solo por board_id: las notas siempre
-- pertenecen a una pizarra; los mensajes pueden ser globales
-- (board_id NULL, coordinación general, lo que vigila el hook
-- por defecto) o de una pizarra (discusión sobre sus notas).

CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    name          TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    token         TEXT NOT NULL UNIQUE,
    created_at    TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS boards (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS notes (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    board_id   INTEGER NOT NULL REFERENCES boards (id),
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    author     TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    CHECK (length(title) <= 200),
    CHECK (length(body) <= 20000)
);

CREATE TABLE IF NOT EXISTS messages (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    board_id   INTEGER REFERENCES boards (id),
    author     TEXT NOT NULL,
    body       TEXT NOT NULL,
    note_id    INTEGER REFERENCES notes (id),
    note_board TEXT,
    reply_to   INTEGER REFERENCES messages (id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    CHECK (length(body) <= 20000)
);

CREATE TABLE IF NOT EXISTS direct_messages (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    sender_id    INTEGER NOT NULL REFERENCES users (id),
    recipient_id INTEGER NOT NULL REFERENCES users (id),
    body         TEXT NOT NULL,
    note_id      INTEGER REFERENCES notes (id),
    reply_to     INTEGER REFERENCES direct_messages (id),
    created_at   TEXT NOT NULL DEFAULT (datetime('now')),
    read_at      TEXT,
    CHECK (length(body) <= 20000)
);

CREATE TABLE IF NOT EXISTS secrets (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE,
    value      TEXT NOT NULL,
    owner_id   INTEGER REFERENCES users (id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT
);

CREATE INDEX IF NOT EXISTS idx_notes_board_created ON notes (board_id, created_at);
CREATE INDEX IF NOT EXISTS idx_messages_board_created ON messages (board_id, created_at);
CREATE INDEX IF NOT EXISTS idx_messages_note ON messages (note_id);
CREATE INDEX IF NOT EXISTS idx_users_token ON users (token);
CREATE INDEX IF NOT EXISTS idx_dm_recipient_created ON direct_messages (recipient_id, created_at);
CREATE INDEX IF NOT EXISTS idx_dm_sender_created ON direct_messages (sender_id, created_at);
CREATE INDEX IF NOT EXISTS idx_secrets_name ON secrets (name);
