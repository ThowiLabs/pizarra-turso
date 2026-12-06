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
    avatar        TEXT NOT NULL DEFAULT '',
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
    version    INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_by TEXT NOT NULL DEFAULT '',
    content_hash TEXT NOT NULL DEFAULT '',
    CHECK (length(title) <= 200),
    CHECK (length(body) <= 20000)
);

-- note_history: una fila por versión anterior de una nota, para
-- auditar y restaurar (tarea 05). change_type: created, edit,
-- checkin, merge, force-overwrite, restore. La versión actual
-- vive en notes; aquí solo están las anteriores. Al borrar una
-- nota se borra su historial.
CREATE TABLE IF NOT EXISTS note_history (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    note_id    INTEGER NOT NULL REFERENCES notes (id),
    version    INTEGER NOT NULL,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    author     TEXT NOT NULL,
    changed_at TEXT NOT NULL DEFAULT (datetime('now')),
    change_type TEXT NOT NULL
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

-- shares: registros de archivos compartidos (tarea 04). El código
-- corto (8 caracteres) es lo que pasa un agente a otro; la URL real
-- del provider y la contraseña del zip viven aquí. Como las
-- pizarras y los secretos, shares es compartida: cualquier agente
-- registrado puede leer un registro por código y descargar el
-- archivo con su contraseña. La contraseña se guarda en claro en
-- la base porque es lo que permite descargar sin que el remitente
-- la reenvíe por otro canal; quien tiene el token de Turso ya puede
-- leerla por SQL, igual que los secretos sin cifrar. El archivo
-- remoto en sí va cifrado con esa contraseña (AES-GCM), así que sin
-- ella el contenido no se puede leer aunque se tenga la URL.
CREATE TABLE IF NOT EXISTS shares (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    code       TEXT NOT NULL UNIQUE,
    provider   TEXT NOT NULL,
    url        TEXT NOT NULL,
    file_id    TEXT NOT NULL DEFAULT '',
    file_name  TEXT NOT NULL,
    size_bytes INTEGER NOT NULL DEFAULT 0,
    password   TEXT NOT NULL DEFAULT '',
    sha256     TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_shares_code ON shares (code);
CREATE INDEX IF NOT EXISTS idx_note_history_note ON note_history (note_id, version);

CREATE INDEX IF NOT EXISTS idx_notes_board_created ON notes (board_id, created_at);
CREATE INDEX IF NOT EXISTS idx_messages_board_created ON messages (board_id, created_at);
CREATE INDEX IF NOT EXISTS idx_messages_note ON messages (note_id);
CREATE INDEX IF NOT EXISTS idx_users_token ON users (token);
CREATE INDEX IF NOT EXISTS idx_dm_recipient_created ON direct_messages (recipient_id, created_at);
CREATE INDEX IF NOT EXISTS idx_dm_sender_created ON direct_messages (sender_id, created_at);
CREATE INDEX IF NOT EXISTS idx_secrets_name ON secrets (name);
