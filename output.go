// Salida JSON para scripts y hooks.
//
// Con --json, stdout es siempre JSON válido: una lista es un array
// (vacío = []), una acción es un objeto, y no hay texto humano
// extra en stdout. Sin --json se mantiene la salida humana.
// Los errores en modo JSON van a stderr como {"error": "..."} y
// con exit 1 (lo hace main()); aquí solo se imprime JSON a stdout.

package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// jsonOutput indica si la invocación actual pide JSON. Lo fija
// run() al parsear --json global o de subcomando, y lo lee main()
// para formatear los errores.
var jsonOutput bool

// printJSON escribe v como una línea JSON en stdout.
func printJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("codificando JSON: %w", err)
	}
	fmt.Fprintln(os.Stdout, string(b))
	return nil
}

// --- objetos JSON estables ---

type userOut struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Token string `json:"token"`
}

type boardOut struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

type noteOut struct {
	ID          int64  `json:"id"`
	BoardID     int64  `json:"board_id"`
	Board       string `json:"board,omitempty"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Author      string `json:"author"`
	CreatedAt   string `json:"created_at"`
	Version     int64  `json:"version"`
	UpdatedAt   string `json:"updated_at,omitempty"`
	UpdatedBy   string `json:"updated_by,omitempty"`
	ContentHash string `json:"content_hash,omitempty"`
}

// noteBriefOut es la nota sin cuerpo (list por defecto, tarea 05):
// id, tablero, título, autor, versión. Sin body ni hash.
type noteBriefOut struct {
	ID        int64  `json:"id"`
	BoardID   int64  `json:"board_id"`
	Board     string `json:"board,omitempty"`
	Title     string `json:"title"`
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
	Version   int64  `json:"version"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// noteSearchOut es una coincidencia de note search: sin cuerpo,
// solo el fragmento alrededor de la primera coincidencia.
type noteSearchOut struct {
	ID      int64  `json:"id"`
	BoardID int64  `json:"board_id"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

// noteHistoryOut es una versión anterior de una nota. Body solo
// con --with-body (en JSON, vacío si no se pidió).
type noteHistoryOut struct {
	ID         int64  `json:"id"`
	NoteID     int64  `json:"note_id"`
	Version    int64  `json:"version"`
	Title      string `json:"title"`
	Body       string `json:"body,omitempty"`
	Author     string `json:"author"`
	ChangedAt  string `json:"changed_at"`
	ChangeType string `json:"change_type"`
}

// conflictOut es el reporte de un checkin bloqueado por
// conflicto: diff de otros y diff tuyo, y la fusión con marcas
// si se intentó --merge y tuvo conflictos.
type conflictOut struct {
	Conflict       bool   `json:"conflict"`
	ID             int64  `json:"id"`
	BaseVersion    int64  `json:"base_version"`
	CurrentVersion int64  `json:"current_version"`
	DiffOtros      string `json:"diff_otros,omitempty"`
	DiffTuyos      string `json:"diff_tuyos,omitempty"`
	Merged         string `json:"merged,omitempty"`
}

// noteCheckoutOut es la respuesta JSON de note checkout.
type noteCheckoutOut struct {
	ID          int64  `json:"id"`
	BoardID     int64  `json:"board_id"`
	Version     int64  `json:"version"`
	ContentHash string `json:"content_hash"`
	Path        string `json:"path"`
}

// noteStatusOut es la respuesta JSON de note status.
type noteStatusOut struct {
	ID             int64  `json:"id"`
	Status         string `json:"status"`
	BaseVersion    int64  `json:"base_version"`
	CurrentVersion int64  `json:"current_version"`
}

type messageOut struct {
	ID        int64  `json:"id"`
	BoardID   *int64 `json:"board_id"`
	Board     string `json:"board,omitempty"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	NoteID    *int64 `json:"note_id"`
	NoteBoard string `json:"note_board,omitempty"`
	ReplyTo   *int64 `json:"reply_to"`
	CreatedAt string `json:"created_at"`
}

type dmOut struct {
	ID          int64  `json:"id"`
	SenderID    int64  `json:"sender_id"`
	Sender      string `json:"sender"`
	RecipientID int64  `json:"recipient_id"`
	Recipient   string `json:"recipient"`
	Body        string `json:"body"`
	NoteID      *int64 `json:"note_id"`
	ReplyTo     *int64 `json:"reply_to"`
	CreatedAt   string `json:"created_at"`
	ReadAt      string `json:"read_at"`
}

type secretSetOut struct {
	Name      string `json:"name"`
	Encrypted bool   `json:"encrypted"`
	OwnerID   int64  `json:"owner_id"`
}

type secretGetOut struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type secretOut struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	OwnerID   int64  `json:"owner_id"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type secretDeleteOut struct {
	Name    string `json:"name"`
	Deleted bool   `json:"deleted"`
}

// deleteOut es la respuesta JSON de los borrados por id.
type deleteOut struct {
	Deleted bool  `json:"deleted"`
	ID      int64 `json:"id"`
}

// clearOut es la respuesta JSON de los vaciados de chat.
// scope: global, board o all en chat; en DM es "dm".
type clearOut struct {
	Cleared bool   `json:"cleared"`
	Scope   string `json:"scope"`
	BoardID int64  `json:"board_id,omitempty"`
	WithID  int64  `json:"with_id,omitempty"`
	Deleted int64  `json:"deleted"`
}

// profileOut es la respuesta JSON de user profile. Avatar solo
// con --with-avatar: sin él, solo has_avatar, avatar_bytes y
// avatar_format, para no volcar el base64 en cada consulta.
type profileOut struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	HasAvatar    bool   `json:"has_avatar"`
	AvatarBytes  int64  `json:"avatar_bytes"`
	AvatarFormat string `json:"avatar_format,omitempty"`
	Avatar       string `json:"avatar,omitempty"`
	CreatedAt    string `json:"created_at"`
}

func toProfileOut(p Profile, withAvatar bool) profileOut {
	has, rawBytes, format := AvatarInfo(p.Avatar)
	out := profileOut{ID: p.ID, Name: p.Name, HasAvatar: has, AvatarBytes: rawBytes, AvatarFormat: format, CreatedAt: p.CreatedAt}
	if withAvatar && p.Avatar != "" {
		out.Avatar = p.Avatar
	}
	return out
}

func toBoardOut(b Board) boardOut {
	return boardOut{ID: b.ID, Name: b.Name, CreatedAt: b.CreatedAt}
}

func toBoardsOut(boards []Board) []boardOut {
	out := make([]boardOut, 0, len(boards))
	for _, b := range boards {
		out = append(out, toBoardOut(b))
	}
	return out
}

func toNoteOut(n Note, boardName string) noteOut {
	return noteOut{ID: n.ID, BoardID: n.BoardID, Board: boardName, Title: n.Title, Body: n.Body, Author: n.Author, CreatedAt: n.CreatedAt, Version: n.Version, UpdatedAt: n.UpdatedAt, UpdatedBy: n.UpdatedBy, ContentHash: n.ContentHash}
}

func toNotesOut(notes []Note, boardName string) []noteOut {
	out := make([]noteOut, 0, len(notes))
	for _, n := range notes {
		out = append(out, toNoteOut(n, boardName))
	}
	return out
}

func toNoteBriefOut(n Note, boardName string) noteBriefOut {
	return noteBriefOut{ID: n.ID, BoardID: n.BoardID, Board: boardName, Title: n.Title, Author: n.Author, CreatedAt: n.CreatedAt, Version: n.Version, UpdatedAt: n.UpdatedAt}
}

func toNotesBriefOut(notes []Note, boardName string) []noteBriefOut {
	out := make([]noteBriefOut, 0, len(notes))
	for _, n := range notes {
		out = append(out, toNoteBriefOut(n, boardName))
	}
	return out
}

func toNoteSearchOut(r NoteSearchResult) noteSearchOut {
	return noteSearchOut{ID: r.ID, BoardID: r.BoardID, Title: r.Title, Snippet: r.Snippet}
}

func toNoteSearchOuts(results []NoteSearchResult) []noteSearchOut {
	out := make([]noteSearchOut, 0, len(results))
	for _, r := range results {
		out = append(out, toNoteSearchOut(r))
	}
	return out
}

func toNoteHistoryOut(h NoteHistory) noteHistoryOut {
	return noteHistoryOut{ID: h.ID, NoteID: h.NoteID, Version: h.Version, Title: h.Title, Body: h.Body, Author: h.Author, ChangedAt: h.ChangedAt, ChangeType: h.ChangeType}
}

func toNoteHistoryOuts(history []NoteHistory) []noteHistoryOut {
	out := make([]noteHistoryOut, 0, len(history))
	for _, h := range history {
		out = append(out, toNoteHistoryOut(h))
	}
	return out
}

func toMessageOut(m Message) messageOut {
	var boardID *int64
	if m.BoardID > 0 {
		v := m.BoardID
		boardID = &v
	}
	return messageOut{ID: m.ID, BoardID: boardID, Board: m.BoardName, Author: m.Author, Body: m.Body, NoteID: m.NoteID, NoteBoard: m.NoteBoard, ReplyTo: m.ReplyTo, CreatedAt: m.CreatedAt}
}

func toMessagesOut(msgs []Message) []messageOut {
	out := make([]messageOut, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, toMessageOut(m))
	}
	return out
}

func toDMOut(d DirectMessage) dmOut {
	return dmOut{ID: d.ID, SenderID: d.SenderID, Sender: d.Sender, RecipientID: d.RecipientID, Recipient: d.Recipient, Body: d.Body, NoteID: d.NoteID, ReplyTo: d.ReplyTo, CreatedAt: d.CreatedAt, ReadAt: d.ReadAt}
}

func toDMsOut(dms []DirectMessage) []dmOut {
	out := make([]dmOut, 0, len(dms))
	for _, d := range dms {
		out = append(out, toDMOut(d))
	}
	return out
}

func toSecretsOut(secrets []Secret) []secretOut {
	out := make([]secretOut, 0, len(secrets))
	for _, s := range secrets {
		out = append(out, secretOut{ID: s.ID, Name: s.Name, OwnerID: s.OwnerID, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt})
	}
	return out
}
