// Apertura de la base y aplicación del esquema, sobre el cliente
// HTTP de internal/turso. Sin driver SQL: cada sentencia es una
// llamada POST a /v2/pipeline. La primera ejecución crea todo
// sola: SELECT 1, esquema idempotente y comprobación de columnas
// con pragma_table_info, sin prompts ni intervención humana.

package main

import (
	"context"
	_ "embed"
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
	if err := db.EnsureColumns(ctx); err != nil {
		return nil, err
	}
	return db, nil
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
	"users":           {"id", "name", "password_hash", "token", "created_at"},
	"boards":          {"id", "name", "created_at"},
	"notes":           {"id", "board_id", "title", "body", "author", "created_at"},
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
		notes, err := db.ListNotes(ctx, id, since)
		if err != nil {
			return false, err
		}
		if len(notes) == 0 {
			break
		}
		for _, n := range notes {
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

// Note es una nota de un tablero.
type Note struct {
	ID        int64
	BoardID   int64
	BoardName string
	Title     string
	Body      string
	Author    string
	CreatedAt string
}

// GetNote busca una nota por id (único en toda la base).
func (db *DB) GetNote(ctx context.Context, id int64) (Note, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, board_id, title, body, author, created_at FROM notes WHERE id = ?", id)
	if err != nil {
		return Note{}, false, err
	}
	if len(res.Rows) == 0 {
		return Note{}, false, nil
	}
	return scanNote(res.Rows[0])
}

func scanNote(row []turso.Value) (Note, bool, error) {
	if len(row) < 6 {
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
	return Note{ID: id, BoardID: boardID, Title: row[2].String(), Body: row[3].String(), Author: row[4].String(), CreatedAt: row[5].String()}, true, nil
}

// AddNote inserta una nota en el tablero dado (por id).
func (db *DB) AddNote(ctx context.Context, boardID int64, title, body, author string) (Note, error) {
	res, err := db.client.Execute(ctx, "INSERT INTO notes (board_id, title, body, author) VALUES (?, ?, ?, ?)", boardID, title, body, author)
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
// del hook, 0 = todas), ordenadas por id, límite 50.
func (db *DB) ListNotes(ctx context.Context, boardID, since int64) ([]Note, error) {
	res, err := db.client.Query(ctx, "SELECT id, board_id, title, body, author, created_at FROM notes WHERE board_id = ? AND id > ? ORDER BY id LIMIT 50", boardID, since)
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

// DeleteNote borra una nota por id. Las referencias a la nota
// en mensajes y DMs se anulan (note_id NULL, note_board ”) para
// no borrar el historial de chat; la nota en sí desaparece.
// Devuelve found=false si no existe.
func (db *DB) DeleteNote(ctx context.Context, id int64) (bool, error) {
	if _, found, err := db.GetNote(ctx, id); err != nil {
		return false, err
	} else if !found {
		return false, nil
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
// 0 = todos), ordenados por id, límite 50. Con all=true, todos
// los ámbitos; con boardID>0, solo esa pizarra; con boardID 0 y
// all=false, solo los globales.
func (db *DB) ListMessages(ctx context.Context, boardID, since int64, all bool) ([]Message, error) {
	var res turso.Result
	var err error
	switch {
	case all:
		res, err = db.client.Query(ctx, "SELECT id, board_id, author, body, note_id, note_board, reply_to, created_at FROM messages WHERE id > ? ORDER BY id LIMIT 50", since)
	case boardID > 0:
		res, err = db.client.Query(ctx, "SELECT id, board_id, author, body, note_id, note_board, reply_to, created_at FROM messages WHERE board_id = ? AND id > ? ORDER BY id LIMIT 50", boardID, since)
	default:
		res, err = db.client.Query(ctx, "SELECT id, board_id, author, body, note_id, note_board, reply_to, created_at FROM messages WHERE board_id IS NULL AND id > ? ORDER BY id LIMIT 50", since)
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
	// Resolver el nombre del tablero para los mensajes de pizarra.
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
