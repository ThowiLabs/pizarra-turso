-- schema.sql: esquema inicial v1 de pizarra-turso (Turso / libSQL, SQLite).
-- Fechas en UTC como texto ISO (datetime('now')). Sin BM25 en v1:
-- la búsqueda es LIKE en la tarea 02; FTS5 queda como pendiente.
-- Los ids de nota son INTEGER PRIMARY KEY AUTOINCREMENT: únicos en
-- toda la base, no solo dentro de un tablero.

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
    board_id   INTEGER NOT NULL REFERENCES boards (id),
    author     TEXT NOT NULL,
    body       TEXT NOT NULL,
    note_id    INTEGER REFERENCES notes (id),
    note_board TEXT,
    reply_to   INTEGER REFERENCES messages (id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    CHECK (length(body) <= 20000)
);

CREATE INDEX IF NOT EXISTS idx_notes_board_created ON notes (board_id, created_at);
CREATE INDEX IF NOT EXISTS idx_messages_board_created ON messages (board_id, created_at);
CREATE INDEX IF NOT EXISTS idx_messages_note ON messages (note_id);
CREATE INDEX IF NOT EXISTS idx_users_token ON users (token);
