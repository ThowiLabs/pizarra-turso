// Apertura de la base y aplicación del esquema, sobre el cliente
// HTTP de internal/turso. Sin driver SQL: cada sentencia es una
// llamada POST a /v2/pipeline. La primera ejecución crea todo
// sola: SELECT 1, esquema idempotente y comprobación de columnas
// con pragma_table_info, sin prompts ni intervención humana.

package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pizarra-turso/internal/turso"
)

//go:embed schema.sql
var schemaSQL string

// DB es la conexión lógica a Turso (cliente HTTP sin estado).
type DB struct {
	client *turso.Client
}

// OpenDB crea el cliente, comprueba la conexión con SELECT 1 y aplica
// schema.sql sentencia por sentencia. El esquema es idempotente
// (IF NOT EXISTS). Después comprueba que las columnas esperadas
// existen en cada tabla, para que una base creada con un esquema
// viejo gane la tabla o columna nueva sin intervención humana.
func OpenDB(ctx context.Context, cfg Config) (*DB, error) {
	if !cfg.IsRemote() {
		return nil, errors.New("modo local no soportado en este build estático: configura TURSO_DATABASE_URL con una base Turso")
	}
	client, err := turso.New(cfg.URL, cfg.Token)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := client.Execute(ctx, "SELECT 1"); err != nil {
		return nil, fmt.Errorf("comprobando conexión: %w", err)
	}
	if err := ApplySchema(ctx, client); err != nil {
		return nil, err
	}
	db := &DB{client: client}
	if err := db.migrateMessagesBoardNullable(ctx); err != nil {
		return nil, err
	}
	if err := db.migrateNotesVersioning(ctx); err != nil {
		return nil, err
	}
	if err := db.migrateUsersAvatar(ctx); err != nil {
		return nil, err
	}
	if err := db.EnsureColumns(ctx); err != nil {
		return nil, err
	}
	return db, nil
}

// migrateNotesVersioning añade a notes las columnas de control de
// cambios (tarea 05) a bases creadas con el esquema viejo, sin
// perder datos. Si las columnas ya existen (base nueva), solo
// hace el backfill de las notas que aún no tienen hash. El
// backfill también deja en note_history la foto de la versión 1
// (change_type=created), para que el checkout/checkin de la
// tarea 06 siempre tenga una base con la que comparar.
// Idempotente: una segunda pasada no encuentra filas sin hash.
func (db *DB) migrateNotesVersioning(ctx context.Context) error {
	res, err := db.client.Query(ctx, `SELECT name FROM pragma_table_info('notes')`)
	if err != nil {
		return fmt.Errorf("comprobando columnas de notes: %w", err)
	}
	have := map[string]bool{}
	for _, row := range res.Rows {
		if len(row) > 0 {
			have[row[0].String()] = true
		}
	}
	for col, def := range map[string]string{
		"version":      "INTEGER NOT NULL DEFAULT 1",
		"updated_at":   "TEXT NOT NULL DEFAULT (datetime('now'))",
		"updated_by":   "TEXT NOT NULL DEFAULT ''",
		"content_hash": "TEXT NOT NULL DEFAULT ''",
	} {
		if have[col] {
			continue
		}
		stmt := fmt.Sprintf("ALTER TABLE notes ADD COLUMN %s %s", col, def)
		if _, err := db.client.Execute(ctx, stmt); err != nil {
			return fmt.Errorf("añadiendo notes.%s: %w", col, err)
		}
	}
	// Backfill de las notas sin hash: versión 1, updated_at =
	// created_at, updated_by = author, hash calculado en Go
	// (SQLite no tiene SHA-256) y foto de la versión 1 en el
	// historial. Las notas nuevas ya nacen con hash (AddNote).
	rows, err := db.client.Query(ctx, "SELECT id, title, body, author, created_at FROM notes WHERE content_hash IS NULL OR content_hash = ''")
	if err != nil {
		return fmt.Errorf("buscando notas sin hash: %w", err)
	}
	for _, row := range rows.Rows {
		if len(row) < 5 {
			continue
		}
		id, err := row[0].Int64()
		if err != nil {
			return fmt.Errorf("leyendo id en backfill: %w", err)
		}
		title, body, author, createdAt := row[1].String(), row[2].String(), row[3].String(), row[4].String()
		hash := noteHash(title, body)
		if _, err := db.client.Execute(ctx, "UPDATE notes SET version = 1, updated_at = ?, updated_by = ?, content_hash = ? WHERE id = ?", createdAt, author, hash, id); err != nil {
			return fmt.Errorf("backfill de nota %d: %w", id, err)
		}
		if _, err := db.client.Execute(ctx, "INSERT INTO note_history (note_id, version, title, body, author, changed_at, change_type) VALUES (?, 1, ?, ?, ?, ?, 'created')", id, title, body, author, createdAt); err != nil {
			return fmt.Errorf("historial de nota %d: %w", id, err)
		}
	}
	return nil
}

// migrateUsersAvatar añade a users la columna avatar (tarea 09) a
// bases creadas con el esquema viejo, sin perder datos. Si ya
// existe (base nueva), no hace nada. Idempotente.
func (db *DB) migrateUsersAvatar(ctx context.Context) error {
	res, err := db.client.Query(ctx, `SELECT name FROM pragma_table_info('users')`)
	if err != nil {
		return fmt.Errorf("comprobando columnas de users: %w", err)
	}
	for _, row := range res.Rows {
		if len(row) > 0 && row[0].String() == "avatar" {
			return nil
		}
	}
	if _, err := db.client.Execute(ctx, "ALTER TABLE users ADD COLUMN avatar TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("añadiendo users.avatar: %w", err)
	}
	return nil
}

// migrateMessagesBoardNullable migra una tabla messages creada
// con board_id NOT NULL (v1) a board_id NULLABLE (NULL = global),
// sin perder datos y sin intervención humana. Si la tabla ya es
// NULLABLE o no existe aún, no hace nada. Recrea la tabla con el
// esquema nuevo preservando las filas (INSERT ... SELECT), tal
// como recomienda SQLite para cambiar una columna, porque ALTER
// no puede quitar un NOT NULL.
func (db *DB) migrateMessagesBoardNullable(ctx context.Context) error {
	res, err := db.client.Query(ctx, `SELECT name, "notnull" FROM pragma_table_info('messages')`)
	if err != nil {
		return fmt.Errorf("comprobando messages.board_id: %w", err)
	}
	notNull := ""
	found := false
	for _, row := range res.Rows {
		if len(row) >= 2 && row[0].String() == "board_id" {
			notNull = row[1].String()
			found = true
		}
	}
	if !found {
		return errors.New("esquema incompleto: falta la columna messages.board_id")
	}
	if notNull == "0" {
		return nil
	}
	steps := []string{
		// Idempotente: una migración anterior fallida puede haber
		// dejado messages_new huérfana; se descarta y se rehace.
		`DROP TABLE IF EXISTS messages_new`,
		`CREATE TABLE messages_new (id INTEGER PRIMARY KEY AUTOINCREMENT, board_id INTEGER REFERENCES boards (id), author TEXT NOT NULL, body TEXT NOT NULL, note_id INTEGER REFERENCES notes (id), note_board TEXT, reply_to INTEGER REFERENCES messages (id), created_at TEXT NOT NULL DEFAULT (datetime('now')), CHECK (length(body) <= 20000))`,
		`INSERT INTO messages_new (id, board_id, author, body, note_id, note_board, reply_to, created_at) SELECT id, board_id, author, body, note_id, note_board, reply_to, created_at FROM messages`,
		`DROP TABLE messages`,
		`ALTER TABLE messages_new RENAME TO messages`,
		`CREATE INDEX IF NOT EXISTS idx_messages_board_created ON messages (board_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_note ON messages (note_id)`,
	}
	for _, stmt := range steps {
		if _, err := db.client.Execute(ctx, stmt); err != nil {
			return fmt.Errorf("migrando messages.board_id a NULLABLE (%s): %w", truncateStmt(stmt), err)
		}
	}
	// Verificar que la migración tuvo efecto.
	res, err = db.client.Query(ctx, `SELECT name, "notnull" FROM pragma_table_info('messages')`)
	if err != nil {
		return fmt.Errorf("verificando migración de messages: %w", err)
	}
	for _, row := range res.Rows {
		if len(row) >= 2 && row[0].String() == "board_id" && row[1].String() != "0" {
			return errors.New("migración de messages.board_id sin efecto")
		}
	}
	return nil
}

// ApplySchema ejecuta cada sentencia de schema.sql. Separa por ";"
// tras quitar las líneas de comentario del encabezado.
func ApplySchema(ctx context.Context, client *turso.Client) error {
	var cleaned strings.Builder
	for _, line := range strings.Split(schemaSQL, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		cleaned.WriteString(line)
		cleaned.WriteString("\n")
	}
	for _, stmt := range strings.Split(cleaned.String(), ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := client.Execute(ctx, stmt); err != nil {
			return fmt.Errorf("aplicando esquema (%s): %w", truncateStmt(stmt), err)
		}
	}
	return nil
}

func truncateStmt(s string) string {
	if len(s) > 60 {
		return s[:60] + "…"
	}
	return s
}

// requiredColumns es lo que debe existir tras aplicar el esquema.
var requiredColumns = map[string][]string{
	"users":           {"id", "name", "password_hash", "token", "avatar", "created_at"},
	"boards":          {"id", "name", "created_at"},
	"notes":           {"id", "board_id", "title", "body", "author", "created_at", "version", "updated_at", "updated_by", "content_hash"},
	"note_history":    {"id", "note_id", "version", "title", "body", "author", "changed_at", "change_type"},
	"messages":        {"id", "board_id", "author", "body", "note_id", "note_board", "reply_to", "created_at"},
	"direct_messages": {"id", "sender_id", "recipient_id", "body", "note_id", "reply_to", "created_at", "read_at"},
	"secrets":         {"id", "name", "value", "owner_id", "created_at", "updated_at"},
	"shares":          {"id", "code", "provider", "url", "file_id", "file_name", "size_bytes", "password", "sha256", "created_at"},
}

// EnsureColumns comprueba con pragma_table_info que cada tabla
// tiene sus columnas. No crea columnas: el esquema ya lo hizo con
// CREATE TABLE IF NOT EXISTS; si falta algo, es error claro en
// vez de un fallo raro más tarde.
func (db *DB) EnsureColumns(ctx context.Context) error {
	for table, want := range requiredColumns {
		// El nombre de tabla viene de requiredColumns (constante
		// interna, no de entrada del usuario): va como literal
		// en la consulta, porque pragma_table_info no acepta
		// el nombre como parámetro ligado en todos los motores.
		res, err := db.client.Query(ctx, fmt.Sprintf("SELECT name FROM pragma_table_info('%s')", table))
		if err != nil {
			return fmt.Errorf("comprobando columnas de %s: %w", table, err)
		}
		have := map[string]bool{}
		for _, row := range res.Rows {
			if len(row) > 0 {
				have[row[0].String()] = true
			}
		}
		for _, col := range want {
			if !have[col] {
				return fmt.Errorf("esquema incompleto: falta la columna %s.%s", table, col)
			}
		}
	}
	return nil
}

// --- helpers de lectura de valores ---

func nullInt64(v turso.Value) (*int64, error) {
	if v.Type == "null" || v.Value == "" {
		return nil, nil
	}
	n, err := v.Int64()
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func parseIDRef(ref string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(ref), 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// --- usuarios ---

// User es un usuario/agente registrado.
type User struct {
	ID           int64
	Name         string
	PasswordHash string
	Token        string
	CreatedAt    string
}

// RegisterUser inserta un usuario. Nombre duplicado: error claro.
func (db *DB) RegisterUser(ctx context.Context, name, hash, token string) (int64, error) {
	res, err := db.client.Execute(ctx, "INSERT INTO users (name, password_hash, token) VALUES (?, ?, ?)", name, hash, token)
	if err != nil {
		if isUniqueErr(err) {
			return 0, errors.New("usuario ya existe")
		}
		return 0, err
	}
	if res.Affected != 1 {
		return 0, errors.New("registro sin efecto")
	}
	return res.LastInsertID, nil
}

// FindUserByName busca por nombre. found=false si no existe.
func (db *DB) FindUserByName(ctx context.Context, name string) (User, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, password_hash, token FROM users WHERE name = ?", name)
	if err != nil {
		return User{}, false, err
	}
	if len(res.Rows) == 0 {
		return User{}, false, nil
	}
	row := res.Rows[0]
	id, err := row[0].Int64()
	if err != nil {
		return User{}, false, err
	}
	return User{ID: id, Name: row[1].String(), PasswordHash: row[2].String(), Token: row[3].String()}, true, nil
}

// FindUserByToken busca por token de agente.
func (db *DB) FindUserByToken(ctx context.Context, token string) (User, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, password_hash, token FROM users WHERE token = ?", token)
	if err != nil {
		return User{}, false, err
	}
	if len(res.Rows) == 0 {
		return User{}, false, nil
	}
	row := res.Rows[0]
	id, err := row[0].Int64()
	if err != nil {
		return User{}, false, err
	}
	return User{ID: id, Name: row[1].String(), PasswordHash: row[2].String(), Token: row[3].String()}, true, nil
}

// FindUserByID busca por id.
func (db *DB) FindUserByID(ctx context.Context, id int64) (User, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, password_hash, token FROM users WHERE id = ?", id)
	if err != nil {
		return User{}, false, err
	}
	if len(res.Rows) == 0 {
		return User{}, false, nil
	}
	row := res.Rows[0]
	uid, err := row[0].Int64()
	if err != nil {
		return User{}, false, err
	}
	return User{ID: uid, Name: row[1].String(), PasswordHash: row[2].String(), Token: row[3].String()}, true, nil
}

// FindUserRef resuelve un usuario por id numérico o por nombre.
func (db *DB) FindUserRef(ctx context.Context, ref string) (User, bool, error) {
	if id, ok := parseIDRef(ref); ok {
		return db.FindUserByID(ctx, id)
	}
	return db.FindUserByName(ctx, ref)
}

// Profile es el perfil público de un usuario: sin hash ni token.
// Avatar es el valor guardado ("gz64:..." o "" si no tiene foto).
type Profile struct {
	ID        int64
	Name      string
	Avatar    string
	CreatedAt string
}

// GetProfile busca el perfil de un usuario por id. found=false
// si no existe. Lee avatar en una consulta propia para no tocar
// los SELECT de auth (FindUserBy*), que no necesitan la foto.
func (db *DB) GetProfile(ctx context.Context, id int64) (Profile, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, avatar, created_at FROM users WHERE id = ?", id)
	if err != nil {
		return Profile{}, false, err
	}
	if len(res.Rows) == 0 {
		return Profile{}, false, nil
	}
	row := res.Rows[0]
	if len(row) < 4 {
		return Profile{}, false, errors.New("fila de perfil incompleta")
	}
	uid, err := row[0].Int64()
	if err != nil {
		return Profile{}, false, err
	}
	return Profile{ID: uid, Name: row[1].String(), Avatar: row[2].String(), CreatedAt: row[3].String()}, true, nil
}

// GetProfileByName busca el perfil de un usuario por nombre.
func (db *DB) GetProfileByName(ctx context.Context, name string) (Profile, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, avatar, created_at FROM users WHERE name = ?", name)
	if err != nil {
		return Profile{}, false, err
	}
	if len(res.Rows) == 0 {
		return Profile{}, false, nil
	}
	row := res.Rows[0]
	if len(row) < 4 {
		return Profile{}, false, errors.New("fila de perfil incompleta")
	}
	uid, err := row[0].Int64()
	if err != nil {
		return Profile{}, false, err
	}
	return Profile{ID: uid, Name: row[1].String(), Avatar: row[2].String(), CreatedAt: row[3].String()}, true, nil
}

// SetAvatar guarda la foto de perfil de un usuario (valor ya
// codificado con EncodeAvatar). found=false si no existe.
func (db *DB) SetAvatar(ctx context.Context, id int64, encoded string) (bool, error) {
	if _, found, err := db.FindUserByID(ctx, id); err != nil {
		return false, err
	} else if !found {
		return false, nil
	}
	res, err := db.client.Execute(ctx, "UPDATE users SET avatar = ? WHERE id = ?", encoded, id)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

// ClearAvatar quita la foto de perfil (avatar a ""). found=false
// si el usuario no existe.
func (db *DB) ClearAvatar(ctx context.Context, id int64) (bool, error) {
	return db.SetAvatar(ctx, id, "")
}

// --- tableros ---

// Board es un tablero.
type Board struct {
	ID        int64
	Name      string
	CreatedAt string
}

// ListBoards devuelve los tableros ordenados por id.
func (db *DB) ListBoards(ctx context.Context) ([]Board, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, created_at FROM boards ORDER BY id")
	if err != nil {
		return nil, err
	}
	boards := make([]Board, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) < 3 {
			continue
		}
		id, err := row[0].Int64()
		if err != nil {
			return nil, fmt.Errorf("leyendo id de tablero: %w", err)
		}
		boards = append(boards, Board{ID: id, Name: row[1].String(), CreatedAt: row[2].String()})
	}
	return boards, nil
}

// CreateBoard crea un tablero con nombre único.
func (db *DB) CreateBoard(ctx context.Context, name string) (Board, error) {
	res, err := db.client.Execute(ctx, "INSERT INTO boards (name) VALUES (?)", name)
	if err != nil {
		if isUniqueErr(err) {
			return Board{}, errors.New("tablero ya existe")
		}
		return Board{}, err
	}
	if res.Affected != 1 {
		return Board{}, errors.New("creación de tablero sin efecto")
	}
	b, found, err := db.GetBoardByID(ctx, res.LastInsertID)
	if err != nil {
		return Board{}, err
	}
	if !found {
		return Board{}, errors.New("tablero creado pero no encontrado")
	}
	return b, nil
}

// GetBoardByID busca un tablero por id.
func (db *DB) GetBoardByID(ctx context.Context, id int64) (Board, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, created_at FROM boards WHERE id = ?", id)
	if err != nil {
		return Board{}, false, err
	}
	if len(res.Rows) == 0 {
		return Board{}, false, nil
	}
	row := res.Rows[0]
	bid, err := row[0].Int64()
	if err != nil {
		return Board{}, false, err
	}
	return Board{ID: bid, Name: row[1].String(), CreatedAt: row[2].String()}, true, nil
}

// GetBoardByName busca un tablero por nombre.
func (db *DB) GetBoardByName(ctx context.Context, name string) (Board, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, created_at FROM boards WHERE name = ?", name)
	if err != nil {
		return Board{}, false, err
	}
	if len(res.Rows) == 0 {
		return Board{}, false, nil
	}
	row := res.Rows[0]
	bid, err := row[0].Int64()
	if err != nil {
		return Board{}, false, err
	}
	return Board{ID: bid, Name: row[1].String(), CreatedAt: row[2].String()}, true, nil
}

// ResolveBoard resuelve un tablero: --board-id tiene preferencia;
// si no hay id, se resuelve --board por nombre. Sin ninguno, error.
func (db *DB) ResolveBoard(ctx context.Context, boardID int64, boardName string) (Board, error) {
	if boardID > 0 {
		b, found, err := db.GetBoardByID(ctx, boardID)
		if err != nil {
			return Board{}, err
		}
		if !found {
			return Board{}, fmt.Errorf("tablero con id %d no existe", boardID)
		}
		return b, nil
	}
	if boardName != "" {
		b, found, err := db.GetBoardByName(ctx, boardName)
		if err != nil {
			return Board{}, err
		}
		if !found {
			return Board{}, fmt.Errorf("tablero %q no existe", boardName)
		}
		return b, nil
	}
	return Board{}, errors.New("falta --board-id o --board")
}

// ResolveBoardRef resuelve un tablero por id numérico o por nombre
// (para --note-board y referencias).
func (db *DB) ResolveBoardRef(ctx context.Context, ref string) (Board, error) {
	if id, ok := parseIDRef(ref); ok {
		b, found, err := db.GetBoardByID(ctx, id)
		if err != nil {
			return Board{}, err
		}
		if !found {
			return Board{}, fmt.Errorf("tablero con id %d no existe", id)
		}
		return b, nil
	}
	b, found, err := db.GetBoardByName(ctx, ref)
	if err != nil {
		return Board{}, err
	}
	if !found {
		return Board{}, fmt.Errorf("tablero %q no existe", ref)
	}
	return b, nil
}

// RenameBoard renombra un tablero por id. El nombre nuevo debe ser
// único; las notas y mensajes guardan board_id, así el renombre
// no rompe ninguna referencia.
func (db *DB) RenameBoard(ctx context.Context, id int64, newName string) (Board, error) {
	if _, found, err := db.GetBoardByID(ctx, id); err != nil {
		return Board{}, err
	} else if !found {
		return Board{}, fmt.Errorf("tablero con id %d no existe", id)
	}
	res, err := db.client.Execute(ctx, "UPDATE boards SET name = ? WHERE id = ?", newName, id)
	if err != nil {
		if isUniqueErr(err) {
			return Board{}, errors.New("ya existe un tablero con ese nombre")
		}
		return Board{}, err
	}
	if res.Affected != 1 {
		return Board{}, fmt.Errorf("tablero con id %d no existe", id)
	}
	b, found, err := db.GetBoardByID(ctx, id)
	if err != nil {
		return Board{}, err
	}
	if !found {
		return Board{}, fmt.Errorf("tablero con id %d no existe", id)
	}
	return b, nil
}

// DeleteBoard borra un tablero por id, en cascada: las referencias
// a sus notas en mensajes globales se anulan (note_id NULL,
// note_board ”), los mensajes de esa pizarra y sus notas se
// borran, y por último el tablero. Los mensajes de otras
// pizarras no se tocan. Devuelve found=false si no existe.
// deuda-tecnica: ListNotes pagina de 50 en 50; un tablero con
// muchas notas tarda más, pero se borran todas, sin límite total.
func (db *DB) DeleteBoard(ctx context.Context, id int64) (bool, error) {
	b, found, err := db.GetBoardByID(ctx, id)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	// Notas del tablero, paginando con since hasta agotarlas.
	var since int64
	for {
		notes, err := db.ListNotes(ctx, id, since, 50)
		if err != nil {
			return false, err
		}
		if len(notes) == 0 {
			break
		}
		for _, n := range notes {
			if _, err := db.client.Execute(ctx, "DELETE FROM note_history WHERE note_id = ?", n.ID); err != nil {
				return false, err
			}
			if _, err := db.client.Execute(ctx, "UPDATE messages SET note_id = NULL, note_board = '' WHERE note_id = ?", n.ID); err != nil {
				return false, err
			}
			if _, err := db.client.Execute(ctx, "UPDATE direct_messages SET note_id = NULL WHERE note_id = ?", n.ID); err != nil {
				return false, err
			}
			since = n.ID
		}
	}
	// Referencias al tablero en sí (mensaje global con note_board
	// y sin nota): se anulan, no se borra el mensaje.
	if _, err := db.client.Execute(ctx, "UPDATE messages SET note_board = '' WHERE note_board = ?", b.Name); err != nil {
		return false, err
	}
	if _, err := db.client.Execute(ctx, "DELETE FROM messages WHERE board_id = ?", id); err != nil {
		return false, err
	}
	if _, err := db.client.Execute(ctx, "DELETE FROM notes WHERE board_id = ?", id); err != nil {
		return false, err
	}
	res, err := db.client.Execute(ctx, "DELETE FROM boards WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

// DeleteUser borra un usuario por id. Cascada documentada: se
// borran sus DMs (enviados y recibidos) y sus secretos; los
// mensajes de chat conservan el nombre del autor como texto
// (no tienen FK a users). Devuelve found=false si no existe.
// Quién puede borrar a quién lo decide el CLI (solo uno mismo).
func (db *DB) DeleteUser(ctx context.Context, id int64) (bool, error) {
	if _, found, err := db.FindUserByID(ctx, id); err != nil {
		return false, err
	} else if !found {
		return false, nil
	}
	if _, err := db.client.Execute(ctx, "DELETE FROM direct_messages WHERE sender_id = ?", id); err != nil {
		return false, err
	}
	if _, err := db.client.Execute(ctx, "DELETE FROM direct_messages WHERE recipient_id = ?", id); err != nil {
		return false, err
	}
	if _, err := db.client.Execute(ctx, "DELETE FROM secrets WHERE owner_id = ?", id); err != nil {
		return false, err
	}
	res, err := db.client.Execute(ctx, "DELETE FROM users WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

// --- notas ---

// Note es una nota de un tablero. Version, UpdatedAt, UpdatedBy y
// ContentHash son el control de cambios de la tarea 05: cada
// edición sube version en 1 y recalcula el hash; el bloqueo
// optimista compara version antes de escribir.
type Note struct {
	ID          int64
	BoardID     int64
	BoardName   string
	Title       string
	Body        string
	Author      string
	CreatedAt   string
	Version     int64
	UpdatedAt   string
	UpdatedBy   string
	ContentHash string
}

// noteHash es el hash de contenido de una nota: SHA-256 en hex de
// título + "\n" + cuerpo. Lo calculan AddNote, EditNote y la
// migración; el checkout/checkin lo compara para detectar cambios.
func noteHash(title, body string) string {
	sum := sha256.Sum256([]byte(title + "\n" + body))
	return hex.EncodeToString(sum[:])
}

// noteColumns es la lista canónica de columnas de notes, en el
// orden que usan GetNote, ListNotes y SearchNotes.
const noteColumns = "id, board_id, title, body, author, created_at, version, updated_at, updated_by, content_hash"

// GetNote busca una nota por id (único en toda la base).
func (db *DB) GetNote(ctx context.Context, id int64) (Note, bool, error) {
	res, err := db.client.Query(ctx, "SELECT "+noteColumns+" FROM notes WHERE id = ?", id)
	if err != nil {
		return Note{}, false, err
	}
	if len(res.Rows) == 0 {
		return Note{}, false, nil
	}
	return scanNote(res.Rows[0])
}

func scanNote(row []turso.Value) (Note, bool, error) {
	if len(row) < 10 {
		return Note{}, false, errors.New("fila de nota incompleta")
	}
	id, err := row[0].Int64()
	if err != nil {
		return Note{}, false, err
	}
	boardID, err := row[1].Int64()
	if err != nil {
		return Note{}, false, err
	}
	version, err := row[6].Int64()
	if err != nil {
		return Note{}, false, err
	}
	return Note{ID: id, BoardID: boardID, Title: row[2].String(), Body: row[3].String(), Author: row[4].String(), CreatedAt: row[5].String(), Version: version, UpdatedAt: row[7].String(), UpdatedBy: row[8].String(), ContentHash: row[9].String()}, true, nil
}

// AddNote inserta una nota en el tablero dado (por id). Nace en
// versión 1, con updated_by = author y su hash de contenido.
func (db *DB) AddNote(ctx context.Context, boardID int64, title, body, author string) (Note, error) {
	res, err := db.client.Execute(ctx, "INSERT INTO notes (board_id, title, body, author, updated_by, content_hash) VALUES (?, ?, ?, ?, ?, ?)", boardID, title, body, author, author, noteHash(title, body))
	if err != nil {
		return Note{}, err
	}
	if res.Affected != 1 {
		return Note{}, errors.New("creación de nota sin efecto")
	}
	n, found, err := db.GetNote(ctx, res.LastInsertID)
	if err != nil {
		return Note{}, err
	}
	if !found {
		return Note{}, errors.New("nota creada pero no encontrada")
	}
	return n, nil
}

// ListNotes lista las notas de un tablero, con id > since (watermark
// del hook, 0 = todas), ordenadas por id. limit <= 0 = 50.
func (db *DB) ListNotes(ctx context.Context, boardID, since, limit int64) ([]Note, error) {
	if limit <= 0 {
		limit = 50
	}
	res, err := db.client.Query(ctx, "SELECT "+noteColumns+" FROM notes WHERE board_id = ? AND id > ? ORDER BY id LIMIT ?", boardID, since, limit)
	if err != nil {
		return nil, err
	}
	notes := make([]Note, 0, len(res.Rows))
	for _, row := range res.Rows {
		n, _, err := scanNote(row)
		if err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, nil
}

// NoteSearchResult es una coincidencia de note search: sin cuerpo
// completo, solo un fragmento alrededor de la primera coincidencia.
type NoteSearchResult struct {
	ID      int64
	BoardID int64
	Title   string
	Snippet string
}

// SearchNotes busca una palabra en título y cuerpo. Sin boardID ni
// noteID, busca en todas las pizarras (global); con boardID, solo
// en ese tablero; con noteID, solo dentro de esa nota. LIKE con
// %, _ y \ escapados. limit <= 0 = 10, máx 50.
func (db *DB) SearchNotes(ctx context.Context, query string, boardID, noteID, limit int64) ([]NoteSearchResult, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	pattern := "%" + esc.Replace(query) + "%"
	var res turso.Result
	var err error
	switch {
	case noteID > 0:
		res, err = db.client.Query(ctx, "SELECT "+noteColumns+" FROM notes WHERE (title LIKE ? OR body LIKE ?) AND id = ? ORDER BY id LIMIT ?", pattern, pattern, noteID, limit)
	case boardID > 0:
		res, err = db.client.Query(ctx, "SELECT "+noteColumns+" FROM notes WHERE (title LIKE ? OR body LIKE ?) AND board_id = ? ORDER BY id LIMIT ?", pattern, pattern, boardID, limit)
	default:
		res, err = db.client.Query(ctx, "SELECT "+noteColumns+" FROM notes WHERE (title LIKE ? OR body LIKE ?) ORDER BY id LIMIT ?", pattern, pattern, limit)
	}
	if err != nil {
		return nil, err
	}
	out := make([]NoteSearchResult, 0, len(res.Rows))
	for _, row := range res.Rows {
		n, _, err := scanNote(row)
		if err != nil {
			return nil, err
		}
		out = append(out, NoteSearchResult{ID: n.ID, BoardID: n.BoardID, Title: n.Title, Snippet: searchSnippet(n.Title, n.Body, query)})
	}
	return out, nil
}

// searchSnippet devuelve ~120 caracteres alrededor de la primera
// coincidencia de query (insensible a mayúsculas) en título o
// cuerpo, con … en los extremos recortados. Sin coincidencia
// (no debería pasar: el LIKE ya filtró), devuelve el inicio.
func searchSnippet(title, body, query string) string {
	text := title
	if strings.Contains(strings.ToLower(body), strings.ToLower(query)) {
		text = body
	}
	lower := strings.ToLower(text)
	idx := strings.Index(lower, strings.ToLower(query))
	if idx < 0 {
		if len(text) > 120 {
			return text[:120] + "…"
		}
		return text
	}
	// Recortar por runas, no por bytes, para no partir UTF-8.
	runes := []rune(text)
	before := len([]rune(text[:idx]))
	start := before - 60
	if start < 0 {
		start = 0
	}
	end := before + len([]rune(query)) + 60
	if end > len(runes) {
		end = len(runes)
	}
	snip := string(runes[start:end])
	if start > 0 {
		snip = "…" + snip
	}
	if end < len(runes) {
		snip += "…"
	}
	return snip
}

// NoteHistory es una versión anterior de una nota.
type NoteHistory struct {
	ID         int64
	NoteID     int64
	Version    int64
	Title      string
	Body       string
	Author     string
	ChangedAt  string
	ChangeType string
}

// EditNote actualiza título y cuerpo con bloqueo optimista: solo
// escribe si la versión actual es expectedVersion; si otro agente
// la cambió entre la lectura y la escritura, affected es 0 y es
// error (no sobrescribe en silencio). Guarda la versión anterior
// en note_history con changeType, y devuelve la nota nueva.
// changeType: edit, checkin, merge, force-overwrite, restore.
func (db *DB) EditNote(ctx context.Context, id int64, title, body, author string, expectedVersion int64, changeType string) (Note, error) {
	old, found, err := db.GetNote(ctx, id)
	if err != nil {
		return Note{}, err
	}
	if !found {
		return Note{}, fmt.Errorf("nota con id %d no existe", id)
	}
	hash := noteHash(title, body)
	res, err := db.client.Execute(ctx, "UPDATE notes SET title = ?, body = ?, version = version + 1, updated_at = datetime('now'), updated_by = ?, content_hash = ? WHERE id = ? AND version = ?", title, body, author, hash, id, expectedVersion)
	if err != nil {
		return Note{}, err
	}
	if res.Affected != 1 {
		return Note{}, errors.New("la nota cambió desde que la leíste: vuelve a leerla (note get) y reintenta")
	}
	if _, err := db.client.Execute(ctx, "INSERT INTO note_history (note_id, version, title, body, author, changed_at, change_type) VALUES (?, ?, ?, ?, ?, datetime('now'), ?)", id, old.Version, old.Title, old.Body, old.Author, changeType); err != nil {
		return Note{}, fmt.Errorf("guardando historial: %w", err)
	}
	n, found, err := db.GetNote(ctx, id)
	if err != nil {
		return Note{}, err
	}
	if !found {
		return Note{}, fmt.Errorf("nota con id %d no existe", id)
	}
	return n, nil
}

// ListNoteHistory lista las versiones anteriores de una nota,
// ordenadas por versión. withBody=false no trae cuerpos (ahorro
// de tokens); con withBody=true, sí.
func (db *DB) ListNoteHistory(ctx context.Context, noteID int64, withBody bool) ([]NoteHistory, error) {
	var res turso.Result
	var err error
	if withBody {
		res, err = db.client.Query(ctx, "SELECT id, note_id, version, title, body, author, changed_at, change_type FROM note_history WHERE note_id = ? ORDER BY version", noteID)
	} else {
		res, err = db.client.Query(ctx, "SELECT id, note_id, version, title, author, changed_at, change_type FROM note_history WHERE note_id = ? ORDER BY version", noteID)
	}
	if err != nil {
		return nil, err
	}
	out := make([]NoteHistory, 0, len(res.Rows))
	for _, row := range res.Rows {
		h, err := scanNoteHistory(row, withBody)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

// GetNoteHistoryVersion busca la foto de una versión concreta en
// el historial. found=false si esa versión no está guardada.
func (db *DB) GetNoteHistoryVersion(ctx context.Context, noteID, version int64) (NoteHistory, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, note_id, version, title, body, author, changed_at, change_type FROM note_history WHERE note_id = ? AND version = ?", noteID, version)
	if err != nil {
		return NoteHistory{}, false, err
	}
	if len(res.Rows) == 0 {
		return NoteHistory{}, false, nil
	}
	h, err := scanNoteHistory(res.Rows[0], true)
	if err != nil {
		return NoteHistory{}, false, err
	}
	return h, true, nil
}

func scanNoteHistory(row []turso.Value, withBody bool) (NoteHistory, error) {
	if withBody {
		if len(row) < 8 {
			return NoteHistory{}, errors.New("fila de historial incompleta")
		}
		id, err := row[0].Int64()
		if err != nil {
			return NoteHistory{}, err
		}
		noteID, err := row[1].Int64()
		if err != nil {
			return NoteHistory{}, err
		}
		version, err := row[2].Int64()
		if err != nil {
			return NoteHistory{}, err
		}
		return NoteHistory{ID: id, NoteID: noteID, Version: version, Title: row[3].String(), Body: row[4].String(), Author: row[5].String(), ChangedAt: row[6].String(), ChangeType: row[7].String()}, nil
	}
	if len(row) < 7 {
		return NoteHistory{}, errors.New("fila de historial incompleta")
	}
	id, err := row[0].Int64()
	if err != nil {
		return NoteHistory{}, err
	}
	noteID, err := row[1].Int64()
	if err != nil {
		return NoteHistory{}, err
	}
	version, err := row[2].Int64()
	if err != nil {
		return NoteHistory{}, err
	}
	return NoteHistory{ID: id, NoteID: noteID, Version: version, Title: row[3].String(), Author: row[4].String(), ChangedAt: row[5].String(), ChangeType: row[6].String()}, nil
}

// DeleteNote borra una nota por id. Las referencias a la nota
// en mensajes y DMs se anulan (note_id NULL, note_board ”) para
// no borrar el historial de chat; la nota en sí desaparece, y
// con ella su historial de versiones. Devuelve found=false si
// no existe.
func (db *DB) DeleteNote(ctx context.Context, id int64) (bool, error) {
	if _, found, err := db.GetNote(ctx, id); err != nil {
		return false, err
	} else if !found {
		return false, nil
	}
	if _, err := db.client.Execute(ctx, "DELETE FROM note_history WHERE note_id = ?", id); err != nil {
		return false, err
	}
	if _, err := db.client.Execute(ctx, "UPDATE messages SET note_id = NULL, note_board = '' WHERE note_id = ?", id); err != nil {
		return false, err
	}
	if _, err := db.client.Execute(ctx, "UPDATE direct_messages SET note_id = NULL WHERE note_id = ?", id); err != nil {
		return false, err
	}
	res, err := db.client.Execute(ctx, "DELETE FROM notes WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

// --- mensajes de chat ---

// Message es un mensaje de chat de un tablero.
type Message struct {
	ID        int64
	BoardID   int64
	BoardName string
	Author    string
	Body      string
	NoteID    *int64
	NoteBoard string
	ReplyTo   *int64
	CreatedAt string
}

// GetMessage busca un mensaje por id.
func (db *DB) GetMessage(ctx context.Context, id int64) (Message, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, board_id, author, body, note_id, note_board, reply_to, created_at FROM messages WHERE id = ?", id)
	if err != nil {
		return Message{}, false, err
	}
	if len(res.Rows) == 0 {
		return Message{}, false, nil
	}
	return scanMessage(res.Rows[0])
}

func scanMessage(row []turso.Value) (Message, bool, error) {
	if len(row) < 8 {
		return Message{}, false, errors.New("fila de mensaje incompleta")
	}
	id, err := row[0].Int64()
	if err != nil {
		return Message{}, false, err
	}
	// board_id NULL = mensaje global; en Go se representa con 0.
	boardIDPtr, err := nullInt64(row[1])
	if err != nil {
		return Message{}, false, err
	}
	var boardID int64
	if boardIDPtr != nil {
		boardID = *boardIDPtr
	}
	noteID, err := nullInt64(row[4])
	if err != nil {
		return Message{}, false, err
	}
	replyTo, err := nullInt64(row[6])
	if err != nil {
		return Message{}, false, err
	}
	return Message{ID: id, BoardID: boardID, Author: row[2].String(), Body: row[3].String(), NoteID: noteID, NoteBoard: row[5].String(), ReplyTo: replyTo, CreatedAt: row[7].String()}, true, nil
}

// SendMessage inserta un mensaje, validando las referencias: la
// nota debe existir (y estar en el tablero indicado si se da
// note_board; en un mensaje de pizarra, además, debe ser de esa
// pizarra; en un mensaje global puede ser de cualquier pizarra),
// y el mensaje al que responde debe existir en el mismo ámbito
// (global con global, pizarra con pizarra). boardID 0 = global.
// noteBoard se guarda con el nombre canónico del tablero de la
// nota; si solo se referencia un tablero (nota 0), note_id queda
// NULL y note_board es ese tablero.
func (db *DB) SendMessage(ctx context.Context, boardID int64, boardName, author, body string, noteID int64, noteBoard string, replyTo int64) (Message, error) {
	var boardIDArg any
	if boardID > 0 {
		boardIDArg = boardID
	} else {
		boardIDArg = nil
	}
	var noteIDArg any
	var noteBoardArg string
	if noteID > 0 {
		note, found, err := db.GetNote(ctx, noteID)
		if err != nil {
			return Message{}, err
		}
		if !found {
			return Message{}, fmt.Errorf("nota con id %d no existe", noteID)
		}
		if noteBoard != "" {
			nb, err := db.ResolveBoardRef(ctx, noteBoard)
			if err != nil {
				return Message{}, err
			}
			if note.BoardID != nb.ID {
				return Message{}, fmt.Errorf("la nota %d no está en el tablero %q", noteID, nb.Name)
			}
			noteBoardArg = nb.Name
		} else {
			nb, found, err := db.GetBoardByID(ctx, note.BoardID)
			if err != nil {
				return Message{}, err
			}
			if found {
				noteBoardArg = nb.Name
			}
		}
		if boardID > 0 && note.BoardID != boardID {
			return Message{}, fmt.Errorf("la nota %d no está en este tablero", noteID)
		}
		noteIDArg = noteID
	} else if noteBoard != "" {
		nb, err := db.ResolveBoardRef(ctx, noteBoard)
		if err != nil {
			return Message{}, err
		}
		noteBoardArg = nb.Name
		noteIDArg = nil
	} else {
		noteIDArg = nil
	}
	var replyToArg any
	if replyTo > 0 {
		m, found, err := db.GetMessage(ctx, replyTo)
		if err != nil {
			return Message{}, err
		}
		if !found {
			return Message{}, fmt.Errorf("mensaje con id %d no existe", replyTo)
		}
		if m.BoardID != boardID {
			if boardID == 0 {
				return Message{}, fmt.Errorf("el mensaje %d no es global", replyTo)
			}
			return Message{}, fmt.Errorf("el mensaje %d no está en este tablero", replyTo)
		}
		replyToArg = replyTo
	} else {
		replyToArg = nil
	}
	res, err := db.client.Execute(ctx, "INSERT INTO messages (board_id, author, body, note_id, note_board, reply_to) VALUES (?, ?, ?, ?, ?, ?)", boardIDArg, author, body, noteIDArg, noteBoardArg, replyToArg)
	if err != nil {
		return Message{}, err
	}
	if res.Affected != 1 {
		return Message{}, errors.New("envío de mensaje sin efecto")
	}
	m, found, err := db.GetMessage(ctx, res.LastInsertID)
	if err != nil {
		return Message{}, err
	}
	if !found {
		return Message{}, errors.New("mensaje creado pero no encontrado")
	}
	m.BoardName = boardName
	return m, nil
}

// ListMessages lista mensajes con id > since (watermark del hook,
// 0 = todos), ordenados por id. limit <= 0 = 50, máx 50. Con
// last > 0 (máx 50), trae solo los últimos n, devueltos en
// orden cronológico. Con all=true, todos los ámbitos; con
// boardID>0, solo esa pizarra; con boardID 0 y all=false, solo
// los globales.
func (db *DB) ListMessages(ctx context.Context, boardID, since int64, all bool, limit, last int64) ([]Message, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 50 {
		limit = 50
	}
	if last < 0 {
		last = 0
	}
	if last > 50 {
		last = 50
	}
	var res turso.Result
	var err error
	cols := "SELECT id, board_id, author, body, note_id, note_board, reply_to, created_at FROM messages "
	if last > 0 {
		switch {
		case all:
			res, err = db.client.Query(ctx, cols+"WHERE id > ? ORDER BY id DESC LIMIT ?", since, last)
		case boardID > 0:
			res, err = db.client.Query(ctx, cols+"WHERE board_id = ? AND id > ? ORDER BY id DESC LIMIT ?", boardID, since, last)
		default:
			res, err = db.client.Query(ctx, cols+"WHERE board_id IS NULL AND id > ? ORDER BY id DESC LIMIT ?", since, last)
		}
	} else {
		switch {
		case all:
			res, err = db.client.Query(ctx, cols+"WHERE id > ? ORDER BY id LIMIT ?", since, limit)
		case boardID > 0:
			res, err = db.client.Query(ctx, cols+"WHERE board_id = ? AND id > ? ORDER BY id LIMIT ?", boardID, since, limit)
		default:
			res, err = db.client.Query(ctx, cols+"WHERE board_id IS NULL AND id > ? ORDER BY id LIMIT ?", since, limit)
		}
	}
	if err != nil {
		return nil, err
	}
	msgs := make([]Message, 0, len(res.Rows))
	for _, row := range res.Rows {
		m, _, err := scanMessage(row)
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	if last > 0 {
		// --last trae por id desc; devolver en orden cronológico.
		for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
	} // Resolver el nombre del tablero para los mensajes de pizarra.
	for i := range msgs {
		if msgs[i].BoardID > 0 {
			if b, found, err := db.GetBoardByID(ctx, msgs[i].BoardID); err != nil {
				return nil, err
			} else if found {
				msgs[i].BoardName = b.Name
			}
		}
	}
	return msgs, nil
}

// DeleteMessage borra un mensaje por id. Las respuestas a ese
// mensaje se quedan, con reply_to anulado (NULL), para no borrar
// el hilo. Devuelve found=false si no existe.
func (db *DB) DeleteMessage(ctx context.Context, id int64) (bool, error) {
	if _, found, err := db.GetMessage(ctx, id); err != nil {
		return false, err
	} else if !found {
		return false, nil
	}
	if _, err := db.client.Execute(ctx, "UPDATE messages SET reply_to = NULL WHERE reply_to = ?", id); err != nil {
		return false, err
	}
	res, err := db.client.Execute(ctx, "DELETE FROM messages WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

// ClearChat vacía el chat de un ámbito y devuelve cuántos
// mensajes borró. scope es "global" (board_id IS NULL),
// "board" (solo boardID, que debe existir) o "all" (todos).
// No toca notas ni tableros: solo mensajes. Las respuestas no
// dejan huérfanos: una respuesta solo puede apuntar a un mensaje
// de su mismo ámbito (lo valida SendMessage), así que al vaciar
// un ámbito se van también sus respuestas.
func (db *DB) ClearChat(ctx context.Context, scope string, boardID int64) (int64, error) {
	switch scope {
	case "global":
		res, err := db.client.Execute(ctx, "DELETE FROM messages WHERE board_id IS NULL")
		if err != nil {
			return 0, err
		}
		return res.Affected, nil
	case "board":
		if _, found, err := db.GetBoardByID(ctx, boardID); err != nil {
			return 0, err
		} else if !found {
			return 0, fmt.Errorf("tablero con id %d no existe", boardID)
		}
		res, err := db.client.Execute(ctx, "DELETE FROM messages WHERE board_id = ?", boardID)
		if err != nil {
			return 0, err
		}
		return res.Affected, nil
	case "all":
		res, err := db.client.Execute(ctx, "DELETE FROM messages")
		if err != nil {
			return 0, err
		}
		return res.Affected, nil
	default:
		return 0, fmt.Errorf("ámbito de chat desconocido %q", scope)
	}
}
