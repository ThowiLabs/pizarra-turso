// Mock con estado del pipeline de Turso para tests.
//
// Simula una base en memoria: entiende las sentencias exactas
// que usa el código (SELECT/INSERT/UPDATE con ? y PRAGMA) y
// devuelve respuestas con el formato del pipeline v2. No es
// un SQLite real: solo cubre los patrones usados por db.go,
// dm.go y secrets.go. Si el código cambia una sentencia, el
// mock debe cambiar con ella.

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type mockUser struct {
	id                int64
	name, hash, token string
	avatar            string
}

type mockBoard struct {
	id        int64
	name      string
	createdAt string
}

type mockNote struct {
	id, boardID                    int64
	title, body, author, createdAt string
	version                        int64
	updatedAt, updatedBy, hash     string
}

type mockNoteHistory struct {
	id, noteID, version   int64
	title, body, author   string
	changedAt, changeType string
}

type mockMessage struct {
	id, boardID  int64 // boardID 0 = global
	author, body string
	noteID       *int64
	noteBoard    string
	replyTo      *int64
	createdAt    string
}

type mockDM struct {
	id, senderID, recipientID int64
	body                      string
	noteID                    *int64
	replyTo                   *int64
	createdAt                 string
	readAt                    string
}

type mockSecret struct {
	id      int64
	name    string
	value   string
	ownerID int64
}

type mockShare struct {
	id        int64
	code      string
	provider  string
	url       string
	fileID    string
	fileName  string
	sizeBytes int64
	password  string
	sha256    string
	createdAt string
}

type mockDB struct {
	mu                 sync.Mutex
	users              map[int64]*mockUser
	usersByName        map[string]int64
	usersByToken       map[string]int64
	boards             map[int64]*mockBoard
	boardsByName       map[string]int64
	notes              map[int64]*mockNote
	noteHistory        map[int64]*mockNoteHistory
	messages           map[int64]*mockMessage
	dms                map[int64]*mockDM
	secrets            map[string]*mockSecret
	shares             map[string]*mockShare
	nextUser           int64
	nextBoard          int64
	nextNote           int64
	nextHistory        int64
	nextMessage        int64
	nextDM             int64
	nextSecret         int64
	nextShare          int64
	oldMessagesNotNull bool
}

func newMockDB() *mockDB {
	return &mockDB{
		users:        map[int64]*mockUser{},
		usersByName:  map[string]int64{},
		usersByToken: map[string]int64{},
		boards:       map[int64]*mockBoard{},
		boardsByName: map[string]int64{},
		notes:        map[int64]*mockNote{},
		noteHistory:  map[int64]*mockNoteHistory{},
		messages:     map[int64]*mockMessage{},
		dms:          map[int64]*mockDM{},
		secrets:      map[string]*mockSecret{},
		shares:       map[string]*mockShare{},
		nextUser:     1, nextBoard: 1, nextNote: 1, nextHistory: 1, nextMessage: 1, nextDM: 1, nextSecret: 1, nextShare: 1,
	}
}

type mockCell struct {
	Type  string  `json:"type"`
	Value *string `json:"value"`
}

type mockPipelineResp struct {
	Results []struct {
		Type     string `json:"type"`
		Response *struct {
			Type   string `json:"type"`
			Result *struct {
				Cols []struct {
					Name string `json:"name"`
				} `json:"cols"`
				Rows             [][]mockCell `json:"rows"`
				AffectedRowCount int64        `json:"affected_row_count"`
				LastInsertRowID  int64        `json:"last_insert_rowid"`
			} `json:"result"`
		} `json:"response"`
		Error *struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	} `json:"results"`
}

func strCell(s string) mockCell {
	return mockCell{Type: "text", Value: &s}
}

func intCell(n int64) mockCell {
	return mockCell{Type: "integer", Value: ptrStr(strconv.FormatInt(n, 10))}
}

func nullCell() mockCell { return mockCell{Type: "null", Value: nil} }

func ptrStr(s string) *string { return &s }

func (m *mockDB) buildResponse(cols []string, rows [][]mockCell, affected, lastID int64, errMsg string) []byte {
	type col struct {
		Name string `json:"name"`
	}
	type result struct {
		Cols             []col        `json:"cols"`
		Rows             [][]mockCell `json:"rows"`
		AffectedRowCount int64        `json:"affected_row_count"`
		LastInsertRowID  int64        `json:"last_insert_rowid"`
	}
	type response struct {
		Type   string  `json:"type"`
		Result *result `json:"result"`
	}
	type item struct {
		Type     string    `json:"type"`
		Response *response `json:"response,omitempty"`
		Error    *struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error,omitempty"`
	}
	type resp struct {
		Results []item `json:"results"`
	}
	var out resp
	if errMsg != "" {
		out.Results = []item{{Type: "error", Error: &struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}{Message: errMsg}}}
	} else {
		cs := make([]col, 0, len(cols))
		for _, c := range cols {
			cs = append(cs, col{Name: c})
		}
		if rows == nil {
			rows = [][]mockCell{}
		}
		out.Results = []item{{
			Type:     "ok",
			Response: &response{Type: "execute", Result: &result{Cols: cs, Rows: rows, AffectedRowCount: affected, LastInsertRowID: lastID}},
		}}
	}
	b, _ := json.Marshal(out)
	return b
}

func (m *mockDB) errResponse(msg string) []byte {
	return m.buildResponse(nil, nil, 0, 0, msg)
}

// argValues extrae los valores de los args del pipeline.
func argValues(reqBody []byte) (string, []string, []bool) {
	var req struct {
		Requests []struct {
			Type string `json:"type"`
			Stmt *struct {
				SQL  string `json:"sql"`
				Args []struct {
					Type  string  `json:"type"`
					Value *string `json:"value"`
				} `json:"args"`
			} `json:"stmt"`
		} `json:"requests"`
	}
	_ = json.Unmarshal(reqBody, &req)
	if len(req.Requests) == 0 || req.Requests[0].Stmt == nil {
		return "", nil, nil
	}
	sql := req.Requests[0].Stmt.SQL
	vals := []string{}
	isNull := []bool{}
	for _, a := range req.Requests[0].Stmt.Args {
		if a.Type == "null" || a.Value == nil {
			vals = append(vals, "")
			isNull = append(isNull, true)
		} else {
			vals = append(vals, *a.Value)
			isNull = append(isNull, false)
		}
	}
	return sql, vals, isNull
}

func argInt(vals []string, isNull []bool, i int) (int64, bool) {
	if i >= len(vals) || isNull[i] {
		return 0, false
	}
	n, err := strconv.ParseInt(vals[i], 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func argStr(vals []string, isNull []bool, i int) string {
	if i >= len(vals) {
		return ""
	}
	return vals[i]
}

// pragmaRows devuelve las columnas (nombre, notnull) de una tabla.
func (m *mockDB) pragmaRows(table string) [][]mockCell {
	type col struct {
		name    string
		notNull string
	}
	cols := map[string][]col{
		"users":           {{"id", "0"}, {"name", "1"}, {"password_hash", "1"}, {"token", "1"}, {"avatar", "1"}, {"created_at", "1"}},
		"boards":          {{"id", "0"}, {"name", "1"}, {"created_at", "1"}},
		"notes":           {{"id", "0"}, {"board_id", "1"}, {"title", "1"}, {"body", "1"}, {"author", "1"}, {"created_at", "1"}, {"version", "1"}, {"updated_at", "1"}, {"updated_by", "1"}, {"content_hash", "1"}},
		"note_history":    {{"id", "0"}, {"note_id", "1"}, {"version", "1"}, {"title", "1"}, {"body", "1"}, {"author", "1"}, {"changed_at", "1"}, {"change_type", "1"}},
		"messages":        {{"id", "0"}, {"board_id", "0"}, {"author", "1"}, {"body", "1"}, {"note_id", "0"}, {"note_board", "0"}, {"reply_to", "0"}, {"created_at", "1"}},
		"direct_messages": {{"id", "0"}, {"sender_id", "1"}, {"recipient_id", "1"}, {"body", "1"}, {"note_id", "0"}, {"reply_to", "0"}, {"created_at", "1"}, {"read_at", "0"}},
		"secrets":         {{"id", "0"}, {"name", "1"}, {"value", "1"}, {"owner_id", "0"}, {"created_at", "1"}, {"updated_at", "0"}},
		"shares":          {{"id", "0"}, {"code", "1"}, {"provider", "1"}, {"url", "1"}, {"file_id", "0"}, {"file_name", "1"}, {"size_bytes", "1"}, {"password", "1"}, {"sha256", "1"}, {"created_at", "1"}},
	}
	list, ok := cols[table]
	if !ok {
		return [][]mockCell{}
	}
	if table == "messages" && m.oldMessagesNotNull {
		out := make([]col, len(list))
		copy(out, list)
		for i := range out {
			if out[i].name == "board_id" {
				out[i].notNull = "1"
			}
		}
		list = out
	}
	rows := [][]mockCell{}
	for _, c := range list {
		rows = append(rows, []mockCell{strCell(c.name), strCell(c.notNull)})
	}
	return rows
}

func (m *mockDB) handle(sql string, vals []string, isNull []bool) []byte {
	// PRAGMA.
	if strings.Contains(sql, "pragma_table_info") {
		// Extraer el nombre de tabla entre comillas simples.
		table := ""
		if i := strings.Index(sql, "'"); i >= 0 {
			rest := sql[i+1:]
			if j := strings.Index(rest, "'"); j >= 0 {
				table = rest[:j]
			}
		}
		rows := m.pragmaRows(table)
		if strings.Contains(sql, "\"notnull\"") || strings.Contains(sql, "notnull") {
			return m.buildResponse([]string{"name", "notnull"}, rows, 0, 0, "")
		}
		// Solo nombres: una columna.
		names := [][]mockCell{}
		for _, r := range rows {
			names = append(names, []mockCell{r[0]})
		}
		return m.buildResponse([]string{"name"}, names, 0, 0, "")
	}
	if sql == "SELECT 1" || strings.HasPrefix(sql, "CREATE TABLE") || strings.HasPrefix(sql, "CREATE INDEX") {
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "DROP TABLE") {
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "ALTER TABLE notes ADD COLUMN") {
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "ALTER TABLE users ADD COLUMN") {
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "ALTER TABLE messages_new RENAME TO messages") {
		m.oldMessagesNotNull = false
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "INSERT INTO messages_new") {
		return m.buildResponse(nil, nil, 0, 0, "")
	}

	// --- borrados: UPDATE de anulación de referencias y DELETE ---
	if strings.HasPrefix(sql, "UPDATE messages SET note_id = NULL") {
		id, _ := argInt(vals, isNull, 0)
		var n int64
		for _, msg := range m.messages {
			if msg.noteID != nil && *msg.noteID == id {
				msg.noteID = nil
				msg.noteBoard = ""
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "UPDATE messages SET reply_to = NULL") {
		id, _ := argInt(vals, isNull, 0)
		var n int64
		for _, msg := range m.messages {
			if msg.replyTo != nil && *msg.replyTo == id {
				msg.replyTo = nil
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "UPDATE messages SET note_board = ''") {
		name := argStr(vals, isNull, 0)
		var n int64
		for _, msg := range m.messages {
			if msg.noteBoard == name {
				msg.noteBoard = ""
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "UPDATE direct_messages SET note_id = NULL") {
		id, _ := argInt(vals, isNull, 0)
		var n int64
		for _, d := range m.dms {
			if d.noteID != nil && *d.noteID == id {
				d.noteID = nil
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "UPDATE direct_messages SET reply_to = NULL") {
		id, _ := argInt(vals, isNull, 0)
		var n int64
		for _, d := range m.dms {
			if d.replyTo != nil && *d.replyTo == id {
				d.replyTo = nil
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM notes WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if _, ok := m.notes[id]; ok {
			delete(m.notes, id)
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM notes WHERE board_id = ?") {
		boardID, _ := argInt(vals, isNull, 0)
		var n int64
		for id, note := range m.notes {
			if note.boardID == boardID {
				delete(m.notes, id)
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM messages WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if _, ok := m.messages[id]; ok {
			delete(m.messages, id)
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM messages WHERE board_id = ?") {
		boardID, _ := argInt(vals, isNull, 0)
		var n int64
		for id, msg := range m.messages {
			if msg.boardID == boardID {
				delete(m.messages, id)
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM messages WHERE board_id IS NULL") {
		var n int64
		for id, msg := range m.messages {
			if msg.boardID == 0 {
				delete(m.messages, id)
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if sql == "DELETE FROM messages" {
		n := int64(len(m.messages))
		m.messages = map[int64]*mockMessage{}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM boards WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if b, ok := m.boards[id]; ok {
			delete(m.boardsByName, b.name)
			delete(m.boards, id)
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM direct_messages WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if _, ok := m.dms[id]; ok {
			delete(m.dms, id)
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM direct_messages WHERE sender_id = ?") {
		senderID, _ := argInt(vals, isNull, 0)
		var n int64
		for id, d := range m.dms {
			if d.senderID == senderID {
				delete(m.dms, id)
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM direct_messages WHERE recipient_id = ?") {
		recipientID, _ := argInt(vals, isNull, 0)
		var n int64
		for id, d := range m.dms {
			if d.recipientID == recipientID {
				delete(m.dms, id)
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM direct_messages WHERE ((sender_id") {
		me, _ := argInt(vals, isNull, 0)
		other, _ := argInt(vals, isNull, 1)
		var n int64
		for id, d := range m.dms {
			if (d.senderID == me && d.recipientID == other) || (d.senderID == other && d.recipientID == me) {
				delete(m.dms, id)
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM secrets WHERE owner_id = ?") {
		ownerID, _ := argInt(vals, isNull, 0)
		var n int64
		for name, s := range m.secrets {
			if s.ownerID == ownerID {
				delete(m.secrets, name)
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM users WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if u, ok := m.users[id]; ok {
			delete(m.usersByName, u.name)
			delete(m.usersByToken, u.token)
			delete(m.users, id)
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}

	// --- perfil y avatar (tarea 09): van antes que los SELECT
	// genéricos de users, porque comparten el WHERE pero con
	// columnas distintas (id, name, avatar, created_at).
	if strings.HasPrefix(sql, "SELECT id, name, avatar, created_at FROM users WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if u, ok := m.users[id]; ok {
			return m.buildResponse([]string{"id", "name", "avatar", "created_at"}, [][]mockCell{{intCell(u.id), strCell(u.name), strCell(u.avatar), strCell("2026-12-04 00:00:00")}}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "name", "avatar", "created_at"}, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "SELECT id, name, avatar, created_at FROM users WHERE name = ?") {
		if id, ok := m.usersByName[argStr(vals, isNull, 0)]; ok {
			u := m.users[id]
			return m.buildResponse([]string{"id", "name", "avatar", "created_at"}, [][]mockCell{{intCell(u.id), strCell(u.name), strCell(u.avatar), strCell("2026-12-04 00:00:00")}}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "name", "avatar", "created_at"}, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "UPDATE users SET avatar = ? WHERE id = ?") {
		avatar := argStr(vals, isNull, 0)
		id, _ := argInt(vals, isNull, 1)
		if u, ok := m.users[id]; ok {
			u.avatar = avatar
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}

	// --- users ---
	if strings.Contains(sql, "FROM users WHERE name = ?") {
		if id, ok := m.usersByName[argStr(vals, isNull, 0)]; ok {
			u := m.users[id]
			return m.buildResponse([]string{"id", "name", "password_hash", "token"}, [][]mockCell{{intCell(u.id), strCell(u.name), strCell(u.hash), strCell(u.token)}}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "name", "password_hash", "token"}, nil, 0, 0, "")
	}
	if strings.Contains(sql, "FROM users WHERE token = ?") {
		if id, ok := m.usersByToken[argStr(vals, isNull, 0)]; ok {
			u := m.users[id]
			return m.buildResponse([]string{"id", "name", "password_hash", "token"}, [][]mockCell{{intCell(u.id), strCell(u.name), strCell(u.hash), strCell(u.token)}}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "name", "password_hash", "token"}, nil, 0, 0, "")
	}
	if strings.Contains(sql, "FROM users WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if u, ok := m.users[id]; ok {
			return m.buildResponse([]string{"id", "name", "password_hash", "token"}, [][]mockCell{{intCell(u.id), strCell(u.name), strCell(u.hash), strCell(u.token)}}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "name", "password_hash", "token"}, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "INSERT INTO users") {
		name, hash, token := argStr(vals, isNull, 0), argStr(vals, isNull, 1), argStr(vals, isNull, 2)
		if _, ok := m.usersByName[name]; ok {
			return m.errResponse("UNIQUE constraint failed: users.name")
		}
		id := m.nextUser
		m.nextUser++
		m.users[id] = &mockUser{id: id, name: name, hash: hash, token: token}
		m.usersByName[name] = id
		m.usersByToken[token] = id
		return m.buildResponse(nil, nil, 1, id, "")
	}

	// --- boards ---
	if strings.Contains(sql, "FROM boards ORDER BY id") {
		ids := []int64{}
		for id := range m.boards {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		rows := [][]mockCell{}
		for _, id := range ids {
			b := m.boards[id]
			rows = append(rows, []mockCell{intCell(b.id), strCell(b.name), strCell(b.createdAt)})
		}
		return m.buildResponse([]string{"id", "name", "created_at"}, rows, 0, 0, "")
	}
	if strings.Contains(sql, "FROM boards WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if b, ok := m.boards[id]; ok {
			return m.buildResponse([]string{"id", "name", "created_at"}, [][]mockCell{{intCell(b.id), strCell(b.name), strCell(b.createdAt)}}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "name", "created_at"}, nil, 0, 0, "")
	}
	if strings.Contains(sql, "FROM boards WHERE name = ?") {
		if id, ok := m.boardsByName[argStr(vals, isNull, 0)]; ok {
			b := m.boards[id]
			return m.buildResponse([]string{"id", "name", "created_at"}, [][]mockCell{{intCell(b.id), strCell(b.name), strCell(b.createdAt)}}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "name", "created_at"}, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "INSERT INTO boards") {
		name := argStr(vals, isNull, 0)
		if _, ok := m.boardsByName[name]; ok {
			return m.errResponse("UNIQUE constraint failed: boards.name")
		}
		id := m.nextBoard
		m.nextBoard++
		m.boards[id] = &mockBoard{id: id, name: name, createdAt: "2026-12-04 00:00:00"}
		m.boardsByName[name] = id
		return m.buildResponse(nil, nil, 1, id, "")
	}
	if strings.HasPrefix(sql, "UPDATE boards SET name = ? WHERE id = ?") {
		newName, id := argStr(vals, isNull, 0), func() int64 { n, _ := argInt(vals, isNull, 1); return n }()
		if other, ok := m.boardsByName[newName]; ok && other != id {
			return m.errResponse("UNIQUE constraint failed: boards.name")
		}
		b, ok := m.boards[id]
		if !ok {
			return m.buildResponse(nil, nil, 0, 0, "")
		}
		delete(m.boardsByName, b.name)
		b.name = newName
		m.boardsByName[newName] = id
		return m.buildResponse(nil, nil, 1, 0, "")
	}

	// --- notas ---
	noteCols := []string{"id", "board_id", "title", "body", "author", "created_at", "version", "updated_at", "updated_by", "content_hash"}
	noteRow := func(n *mockNote) []mockCell {
		return []mockCell{intCell(n.id), intCell(n.boardID), strCell(n.title), strCell(n.body), strCell(n.author), strCell(n.createdAt), intCell(n.version), strCell(n.updatedAt), strCell(n.updatedBy), strCell(n.hash)}
	}
	if strings.Contains(sql, "FROM notes WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if n, ok := m.notes[id]; ok {
			return m.buildResponse(noteCols, [][]mockCell{noteRow(n)}, 0, 0, "")
		}
		return m.buildResponse(noteCols, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "INSERT INTO notes") {
		boardID, _ := argInt(vals, isNull, 0)
		id := m.nextNote
		m.nextNote++
		title, body, author := argStr(vals, isNull, 1), argStr(vals, isNull, 2), argStr(vals, isNull, 3)
		m.notes[id] = &mockNote{id: id, boardID: boardID, title: title, body: body, author: author, createdAt: "2026-12-04 00:00:00", version: 1, updatedAt: "2026-12-04 00:00:00", updatedBy: argStr(vals, isNull, 4), hash: argStr(vals, isNull, 5)}
		return m.buildResponse(nil, nil, 1, id, "")
	}
	if strings.Contains(sql, "FROM notes WHERE board_id = ? AND id > ?") {
		boardID, _ := argInt(vals, isNull, 0)
		since, _ := argInt(vals, isNull, 1)
		limit, ok := argInt(vals, isNull, 2)
		if !ok || limit <= 0 {
			limit = 50
		}
		ids := []int64{}
		for id, n := range m.notes {
			if n.boardID == boardID && id > since {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		if int64(len(ids)) > limit {
			ids = ids[:limit]
		}
		rows := [][]mockCell{}
		for _, id := range ids {
			rows = append(rows, noteRow(m.notes[id]))
		}
		return m.buildResponse(noteCols, rows, 0, 0, "")
	}
	if strings.Contains(sql, "title LIKE ?") {
		// Búsqueda: patrón en vals[0] ("%...%"), filtro opcional en
		// vals[2] (board_id o id), límite en el último arg.
		pat := argStr(vals, isNull, 0)
		pat = strings.Trim(pat, "%")
		pat = strings.NewReplacer(`\%`, `%`, `\_`, `_`, `\\`, `\`).Replace(pat)
		patLower := strings.ToLower(pat)
		var boardFilter, noteFilter int64 = -1, -1
		if strings.Contains(sql, "AND board_id = ?") {
			boardFilter, _ = argInt(vals, isNull, 2)
		}
		if strings.Contains(sql, "AND id = ?") {
			noteFilter, _ = argInt(vals, isNull, 2)
		}
		limit, ok := argInt(vals, isNull, len(vals)-1)
		if !ok || limit <= 0 {
			limit = 10
		}
		ids := []int64{}
		for id, n := range m.notes {
			if boardFilter >= 0 && n.boardID != boardFilter {
				continue
			}
			if noteFilter >= 0 && n.id != noteFilter {
				continue
			}
			if patLower == "" || strings.Contains(strings.ToLower(n.title), patLower) || strings.Contains(strings.ToLower(n.body), patLower) {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		if int64(len(ids)) > limit {
			ids = ids[:limit]
		}
		rows := [][]mockCell{}
		for _, id := range ids {
			rows = append(rows, noteRow(m.notes[id]))
		}
		return m.buildResponse(noteCols, rows, 0, 0, "")
	}
	if strings.HasPrefix(sql, "UPDATE notes SET title = ?") {
		// Edición optimista: args título, cuerpo, autor, hash, id, versión.
		title, body, author, hash := argStr(vals, isNull, 0), argStr(vals, isNull, 1), argStr(vals, isNull, 2), argStr(vals, isNull, 3)
		id, _ := argInt(vals, isNull, 4)
		expected, _ := argInt(vals, isNull, 5)
		n, ok := m.notes[id]
		if !ok || n.version != expected {
			return m.buildResponse(nil, nil, 0, 0, "")
		}
		n.title, n.body, n.updatedBy, n.hash = title, body, author, hash
		n.version++
		n.updatedAt = "2026-12-04 00:00:01"
		return m.buildResponse(nil, nil, 1, 0, "")
	}
	if strings.HasPrefix(sql, "UPDATE notes SET version = 1") {
		// Backfill de la migración: args updated_at, updated_by, hash, id.
		updatedAt, updatedBy, hash := argStr(vals, isNull, 0), argStr(vals, isNull, 1), argStr(vals, isNull, 2)
		id, _ := argInt(vals, isNull, 3)
		if n, ok := m.notes[id]; ok {
			n.version = 1
			n.updatedAt, n.updatedBy, n.hash = updatedAt, updatedBy, hash
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "SELECT id, title, body, author, created_at FROM notes WHERE content_hash") {
		rows := [][]mockCell{}
		ids := []int64{}
		for id, n := range m.notes {
			if n.hash == "" {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			n := m.notes[id]
			rows = append(rows, []mockCell{intCell(n.id), strCell(n.title), strCell(n.body), strCell(n.author), strCell(n.createdAt)})
		}
		return m.buildResponse([]string{"id", "title", "body", "author", "created_at"}, rows, 0, 0, "")
	}
	// --- historial de notas ---
	historyRow := func(h *mockNoteHistory, withBody bool) []mockCell {
		if withBody {
			return []mockCell{intCell(h.id), intCell(h.noteID), intCell(h.version), strCell(h.title), strCell(h.body), strCell(h.author), strCell(h.changedAt), strCell(h.changeType)}
		}
		return []mockCell{intCell(h.id), intCell(h.noteID), intCell(h.version), strCell(h.title), strCell(h.author), strCell(h.changedAt), strCell(h.changeType)}
	}
	if strings.HasPrefix(sql, "INSERT INTO note_history") {
		noteID, _ := argInt(vals, isNull, 0)
		id := m.nextHistory
		m.nextHistory++
		if strings.Contains(sql, "datetime('now')") {
			// Edición: args note_id, version, title, body, author, change_type.
			version, _ := argInt(vals, isNull, 1)
			m.noteHistory[id] = &mockNoteHistory{id: id, noteID: noteID, version: version, title: argStr(vals, isNull, 2), body: argStr(vals, isNull, 3), author: argStr(vals, isNull, 4), changedAt: "2026-12-04 00:00:01", changeType: argStr(vals, isNull, 5)}
		} else {
			// Backfill: args note_id, title, body, author, changed_at.
			m.noteHistory[id] = &mockNoteHistory{id: id, noteID: noteID, version: 1, title: argStr(vals, isNull, 1), body: argStr(vals, isNull, 2), author: argStr(vals, isNull, 3), changedAt: argStr(vals, isNull, 4), changeType: "created"}
		}
		return m.buildResponse(nil, nil, 1, id, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM note_history WHERE note_id = ?") {
		noteID, _ := argInt(vals, isNull, 0)
		var n int64
		for id, h := range m.noteHistory {
			if h.noteID == noteID {
				delete(m.noteHistory, id)
				n++
			}
		}
		return m.buildResponse(nil, nil, n, 0, "")
	}
	if strings.Contains(sql, "FROM note_history WHERE note_id = ? AND version = ?") {
		noteID, _ := argInt(vals, isNull, 0)
		version, _ := argInt(vals, isNull, 1)
		cols := []string{"id", "note_id", "version", "title", "body", "author", "changed_at", "change_type"}
		for _, h := range m.noteHistory {
			if h.noteID == noteID && h.version == version {
				return m.buildResponse(cols, [][]mockCell{historyRow(h, true)}, 0, 0, "")
			}
		}
		return m.buildResponse(cols, nil, 0, 0, "")
	}
	if strings.Contains(sql, "FROM note_history WHERE note_id = ?") {
		noteID, _ := argInt(vals, isNull, 0)
		withBody := strings.Contains(sql, ", body,")
		cols := []string{"id", "note_id", "version", "title", "author", "changed_at", "change_type"}
		if withBody {
			cols = []string{"id", "note_id", "version", "title", "body", "author", "changed_at", "change_type"}
		}
		ids := []int64{}
		for id, h := range m.noteHistory {
			if h.noteID == noteID {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return m.noteHistory[ids[i]].version < m.noteHistory[ids[j]].version })
		rows := [][]mockCell{}
		for _, id := range ids {
			rows = append(rows, historyRow(m.noteHistory[id], withBody))
		}
		return m.buildResponse(cols, rows, 0, 0, "")
	}

	// --- messages ---
	if strings.Contains(sql, "FROM messages WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if msg, ok := m.messages[id]; ok {
			return m.buildResponse([]string{"id", "board_id", "author", "body", "note_id", "note_board", "reply_to", "created_at"}, [][]mockCell{m.messageRow(msg)}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "board_id", "author", "body", "note_id", "note_board", "reply_to", "created_at"}, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "INSERT INTO messages") {
		var boardID int64
		if !isNull[0] {
			boardID, _ = argInt(vals, isNull, 0)
		}
		id := m.nextMessage
		m.nextMessage++
		msg := &mockMessage{id: id, boardID: boardID, author: argStr(vals, isNull, 1), body: argStr(vals, isNull, 2), noteBoard: argStr(vals, isNull, 4), createdAt: "2026-12-04 00:00:00"}
		if !isNull[3] {
			n, _ := argInt(vals, isNull, 3)
			msg.noteID = &n
		}
		if !isNull[5] {
			n, _ := argInt(vals, isNull, 5)
			msg.replyTo = &n
		}
		m.messages[id] = msg
		return m.buildResponse(nil, nil, 1, id, "")
	}
	if strings.Contains(sql, "FROM messages WHERE id > ?") {
		since, _ := argInt(vals, isNull, 0)
		return m.buildResponse([]string{"id", "board_id", "author", "body", "note_id", "note_board", "reply_to", "created_at"}, applyLimitRows(sql, vals, isNull, m.messageRows(func(msg *mockMessage) bool { return msg.id > since })), 0, 0, "")
	}
	if strings.Contains(sql, "FROM messages WHERE board_id = ? AND id > ?") {
		boardID, _ := argInt(vals, isNull, 0)
		since, _ := argInt(vals, isNull, 1)
		return m.buildResponse([]string{"id", "board_id", "author", "body", "note_id", "note_board", "reply_to", "created_at"}, applyLimitRows(sql, vals, isNull, m.messageRows(func(msg *mockMessage) bool { return msg.boardID == boardID && msg.id > since })), 0, 0, "")
	}
	if strings.Contains(sql, "FROM messages WHERE board_id IS NULL AND id > ?") {
		since, _ := argInt(vals, isNull, 0)
		return m.buildResponse([]string{"id", "board_id", "author", "body", "note_id", "note_board", "reply_to", "created_at"}, applyLimitRows(sql, vals, isNull, m.messageRows(func(msg *mockMessage) bool { return msg.boardID == 0 && msg.id > since })), 0, 0, "")
	}

	// --- direct_messages ---
	if strings.HasPrefix(sql, "INSERT INTO direct_messages") {
		senderID, _ := argInt(vals, isNull, 0)
		recipientID, _ := argInt(vals, isNull, 1)
		id := m.nextDM
		m.nextDM++
		dm := &mockDM{id: id, senderID: senderID, recipientID: recipientID, body: argStr(vals, isNull, 2), createdAt: "2026-12-04 00:00:00"}
		if !isNull[3] {
			n, _ := argInt(vals, isNull, 3)
			dm.noteID = &n
		}
		if !isNull[4] {
			n, _ := argInt(vals, isNull, 4)
			dm.replyTo = &n
		}
		m.dms[id] = dm
		return m.buildResponse(nil, nil, 1, id, "")
	}
	if strings.Contains(sql, "SELECT COUNT(*) FROM direct_messages") {
		recipientID, _ := argInt(vals, isNull, 0)
		var n int64
		for _, d := range m.dms {
			if d.recipientID == recipientID && d.readAt == "" {
				n++
			}
		}
		return m.buildResponse([]string{"COUNT(*)"}, [][]mockCell{{intCell(n)}}, 0, 0, "")
	}
	if strings.Contains(sql, "FROM direct_messages WHERE id = ?") {
		id, _ := argInt(vals, isNull, 0)
		if d, ok := m.dms[id]; ok {
			return m.buildResponse([]string{"id", "sender_id", "recipient_id", "body", "note_id", "reply_to", "created_at", "read_at"}, [][]mockCell{m.dmRow(d)}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "sender_id", "recipient_id", "body", "note_id", "reply_to", "created_at", "read_at"}, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "UPDATE direct_messages SET read_at") {
		id, _ := argInt(vals, isNull, 0)
		recipientID, _ := argInt(vals, isNull, 1)
		if d, ok := m.dms[id]; ok && d.recipientID == recipientID && d.readAt == "" {
			d.readAt = "2026-12-04 00:00:00"
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.Contains(sql, "FROM direct_messages WHERE recipient_id = ? AND id > ?") {
		recipientID, _ := argInt(vals, isNull, 0)
		since, _ := argInt(vals, isNull, 1)
		unreadOnly := strings.Contains(sql, "read_at IS NULL")
		ids := []int64{}
		for id, d := range m.dms {
			if d.recipientID == recipientID && id > since && (!unreadOnly || d.readAt == "") {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		rows := [][]mockCell{}
		for _, id := range ids {
			rows = append(rows, m.dmRow(m.dms[id]))
		}
		return m.buildResponse([]string{"id", "sender_id", "recipient_id", "body", "note_id", "reply_to", "created_at", "read_at"}, applyLimitRows(sql, vals, isNull, rows), 0, 0, "")
	}
	if strings.Contains(sql, "FROM direct_messages WHERE ((sender_id") {
		me, _ := argInt(vals, isNull, 0)
		other, _ := argInt(vals, isNull, 1)
		since, _ := argInt(vals, isNull, 4)
		ids := []int64{}
		for id, d := range m.dms {
			if ((d.senderID == me && d.recipientID == other) || (d.senderID == other && d.recipientID == me)) && id > since {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		rows := [][]mockCell{}
		for _, id := range ids {
			rows = append(rows, m.dmRow(m.dms[id]))
		}
		return m.buildResponse([]string{"id", "sender_id", "recipient_id", "body", "note_id", "reply_to", "created_at", "read_at"}, applyLimitRows(sql, vals, isNull, rows), 0, 0, "")
	}

	// --- secrets ---
	if strings.HasPrefix(sql, "INSERT INTO secrets") {
		name, value := argStr(vals, isNull, 0), argStr(vals, isNull, 1)
		ownerID, _ := argInt(vals, isNull, 2)
		if s, ok := m.secrets[name]; ok {
			s.value = value
			s.ownerID = ownerID
			return m.buildResponse(nil, nil, 1, s.id, "")
		}
		id := m.nextSecret
		m.nextSecret++
		m.secrets[name] = &mockSecret{id: id, name: name, value: value, ownerID: ownerID}
		return m.buildResponse(nil, nil, 1, id, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM secrets WHERE name = ?") {
		name := argStr(vals, isNull, 0)
		if _, ok := m.secrets[name]; ok {
			delete(m.secrets, name)
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}
	if strings.Contains(sql, "FROM secrets WHERE name = ?") {
		if s, ok := m.secrets[argStr(vals, isNull, 0)]; ok {
			return m.buildResponse([]string{"id", "name", "value", "owner_id", "created_at", "updated_at"}, [][]mockCell{{intCell(s.id), strCell(s.name), strCell(s.value), intCell(s.ownerID), strCell("2026-12-04 00:00:00"), strCell("2026-12-04 00:00:00")}}, 0, 0, "")
		}
		return m.buildResponse([]string{"id", "name", "value", "owner_id", "created_at", "updated_at"}, nil, 0, 0, "")
	}
	if strings.Contains(sql, "FROM secrets ORDER BY name") {
		names := []string{}
		for n := range m.secrets {
			names = append(names, n)
		}
		sort.Strings(names)
		rows := [][]mockCell{}
		for _, n := range names {
			s := m.secrets[n]
			rows = append(rows, []mockCell{intCell(s.id), strCell(s.name), intCell(s.ownerID), strCell("2026-12-04 00:00:00"), strCell("2026-12-04 00:00:00")})
		}
		return m.buildResponse([]string{"id", "name", "owner_id", "created_at", "updated_at"}, rows, 0, 0, "")
	}

	// --- shares ---
	shareCols := []string{"id", "code", "provider", "url", "file_id", "file_name", "size_bytes", "password", "sha256", "created_at"}
	shareRow := func(s *mockShare) []mockCell {
		return []mockCell{intCell(s.id), strCell(s.code), strCell(s.provider), strCell(s.url), strCell(s.fileID), strCell(s.fileName), intCell(s.sizeBytes), strCell(s.password), strCell(s.sha256), strCell(s.createdAt)}
	}
	if strings.HasPrefix(sql, "INSERT INTO shares") {
		code := argStr(vals, isNull, 0)
		if _, ok := m.shares[code]; ok {
			return m.errResponse("UNIQUE constraint failed: shares.code")
		}
		size, _ := argInt(vals, isNull, 5)
		id := m.nextShare
		m.nextShare++
		m.shares[code] = &mockShare{id: id, code: code, provider: argStr(vals, isNull, 1), url: argStr(vals, isNull, 2), fileID: argStr(vals, isNull, 3), fileName: argStr(vals, isNull, 4), sizeBytes: size, password: argStr(vals, isNull, 6), sha256: argStr(vals, isNull, 7), createdAt: "2026-12-04 00:00:00"}
		return m.buildResponse(nil, nil, 1, id, "")
	}
	if strings.HasPrefix(sql, "SELECT") && strings.Contains(sql, "FROM shares WHERE code = ?") {
		if s, ok := m.shares[argStr(vals, isNull, 0)]; ok {
			return m.buildResponse(shareCols, [][]mockCell{shareRow(s)}, 0, 0, "")
		}
		return m.buildResponse(shareCols, nil, 0, 0, "")
	}
	if strings.HasPrefix(sql, "SELECT") && strings.Contains(sql, "FROM shares ORDER BY id") {
		codes := []string{}
		for c := range m.shares {
			codes = append(codes, c)
		}
		sort.Slice(codes, func(i, j int) bool { return m.shares[codes[i]].id < m.shares[codes[j]].id })
		rows := [][]mockCell{}
		for _, c := range codes {
			rows = append(rows, shareRow(m.shares[c]))
		}
		return m.buildResponse(shareCols, rows, 0, 0, "")
	}
	if strings.HasPrefix(sql, "DELETE FROM shares WHERE code = ?") {
		code := argStr(vals, isNull, 0)
		if _, ok := m.shares[code]; ok {
			delete(m.shares, code)
			return m.buildResponse(nil, nil, 1, 0, "")
		}
		return m.buildResponse(nil, nil, 0, 0, "")
	}

	return m.errResponse(fmt.Sprintf("mock: sentencia no soportada: %s", sql))
}

func (m *mockDB) messageRow(msg *mockMessage) []mockCell {
	var board mockCell
	if msg.boardID == 0 {
		board = nullCell()
	} else {
		board = intCell(msg.boardID)
	}
	var note, reply mockCell
	if msg.noteID == nil {
		note = nullCell()
	} else {
		note = intCell(*msg.noteID)
	}
	if msg.replyTo == nil {
		reply = nullCell()
	} else {
		reply = intCell(*msg.replyTo)
	}
	return []mockCell{intCell(msg.id), board, strCell(msg.author), strCell(msg.body), note, strCell(msg.noteBoard), reply, strCell(msg.createdAt)}
}

func (m *mockDB) messageRows(filter func(*mockMessage) bool) [][]mockCell {
	ids := []int64{}
	for id, msg := range m.messages {
		if filter(msg) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	rows := [][]mockCell{}
	for _, id := range ids {
		rows = append(rows, m.messageRow(m.messages[id]))
	}
	return rows
}

// applyLimitRows emula LIMIT ? en el mock: recorta a n filas. Con
// ORDER BY id DESC invierte primero (el cliente real devuelve
// los últimos n en orden descendente; db.go los reordena a
// cronológico). Sin LIMIT ?, devuelve las filas tal cual.
func applyLimitRows(sql string, vals []string, isNull []bool, rows [][]mockCell) [][]mockCell {
	if !strings.Contains(sql, "LIMIT ?") {
		return rows
	}
	n, ok := argInt(vals, isNull, len(vals)-1)
	if !ok || n <= 0 {
		return rows
	}
	if strings.Contains(sql, "ORDER BY id DESC") {
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	if int64(len(rows)) > n {
		rows = rows[:n]
	}
	return rows
}

func (m *mockDB) dmRow(d *mockDM) []mockCell {
	var note, reply mockCell
	if d.noteID == nil {
		note = nullCell()
	} else {
		note = intCell(*d.noteID)
	}
	if d.replyTo == nil {
		reply = nullCell()
	} else {
		reply = intCell(*d.replyTo)
	}
	return []mockCell{intCell(d.id), intCell(d.senderID), intCell(d.recipientID), strCell(d.body), note, reply, strCell(d.createdAt), strCell(d.readAt)}
}

// newMockServer crea un servidor mock con una base vacía.
func newMockServer(t *testing.T) *httptest.Server {
	t.Helper()
	db := newMockDB()
	return newMockServerWithDB(t, db)
}

func newMockServerWithDB(t *testing.T, db *mockDB) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sql, vals, isNull := argValues(body)
		db.mu.Lock()
		defer db.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(db.handle(sql, vals, isNull))
	}))
}

// captureRun ejecuta run() capturando stdout. Devuelve stdout y el error.
func captureRun(t *testing.T, args []string) (string, error) {
	t.Helper()
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	runErr := run(context.Background(), args)
	_ = w.Close()
	os.Stdout = oldStdout
	out, _ := io.ReadAll(r)
	return string(out), runErr
}

// captureRunJSON ejecuta run() con --json y valida que stdout sea JSON.
func captureRunJSON(t *testing.T, args []string) (string, error) {
	t.Helper()
	out, err := captureRun(t, args)
	if err != nil {
		return out, err
	}
	if !json.Valid([]byte(strings.TrimSpace(out))) {
		t.Errorf("stdout no es JSON válido: %q", out)
	}
	return out, nil
}
