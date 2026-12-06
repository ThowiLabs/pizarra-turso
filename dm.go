// Mensajes directos (DM) e inbox.
//
// Tabla separada de messages: un DM no pertenece a ningún tablero,
// es entre dos usuarios. El visto sí vive en la base (read_at,
// marcado con dm read --id, solo por el destinatario), a
// diferencia del chat de tablero, cuyo visto lo lleva el hook en
// su watermark local y lo pasa con --since (ver contexto/003).

package main

import (
	"context"
	"errors"
	"fmt"

	"pizarra-turso/internal/turso"
)

// DirectMessage es un mensaje directo entre dos usuarios.
type DirectMessage struct {
	ID          int64
	SenderID    int64
	Sender      string
	RecipientID int64
	Recipient   string
	Body        string
	NoteID      *int64
	ReplyTo     *int64
	CreatedAt   string
	ReadAt      string
}

// IsRead indica si el destinatario ya lo marcó como leído.
func (dm DirectMessage) IsRead() bool { return dm.ReadAt != "" }

func scanDM(row []turso.Value) (DirectMessage, bool, error) {
	if len(row) < 8 {
		return DirectMessage{}, false, errors.New("fila de DM incompleta")
	}
	id, err := row[0].Int64()
	if err != nil {
		return DirectMessage{}, false, err
	}
	senderID, err := row[1].Int64()
	if err != nil {
		return DirectMessage{}, false, err
	}
	recipientID, err := row[2].Int64()
	if err != nil {
		return DirectMessage{}, false, err
	}
	noteID, err := nullInt64(row[4])
	if err != nil {
		return DirectMessage{}, false, err
	}
	replyTo, err := nullInt64(row[5])
	if err != nil {
		return DirectMessage{}, false, err
	}
	return DirectMessage{ID: id, SenderID: senderID, RecipientID: recipientID, Body: row[3].String(), NoteID: noteID, ReplyTo: replyTo, CreatedAt: row[6].String(), ReadAt: row[7].String()}, true, nil
}

// GetDM busca un DM por id.
func (db *DB) GetDM(ctx context.Context, id int64) (DirectMessage, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, sender_id, recipient_id, body, note_id, reply_to, created_at, read_at FROM direct_messages WHERE id = ?", id)
	if err != nil {
		return DirectMessage{}, false, err
	}
	if len(res.Rows) == 0 {
		return DirectMessage{}, false, nil
	}
	return scanDM(res.Rows[0])
}

// SendDM inserta un DM. La nota referenciada debe existir; el
// mensaje al que responde debe existir y ser de la conversación
// entre remitente y destinatario.
func (db *DB) SendDM(ctx context.Context, sender, recipient User, body string, noteID, replyTo int64) (DirectMessage, error) {
	var noteIDArg any
	if noteID > 0 {
		if _, found, err := db.GetNote(ctx, noteID); err != nil {
			return DirectMessage{}, err
		} else if !found {
			return DirectMessage{}, fmt.Errorf("nota con id %d no existe", noteID)
		}
		noteIDArg = noteID
	} else {
		noteIDArg = nil
	}
	var replyToArg any
	if replyTo > 0 {
		prev, found, err := db.GetDM(ctx, replyTo)
		if err != nil {
			return DirectMessage{}, err
		}
		if !found {
			return DirectMessage{}, fmt.Errorf("mensaje directo con id %d no existe", replyTo)
		}
		samePair := (prev.SenderID == sender.ID && prev.RecipientID == recipient.ID) ||
			(prev.SenderID == recipient.ID && prev.RecipientID == sender.ID)
		if !samePair {
			return DirectMessage{}, fmt.Errorf("el mensaje directo %d no es de esta conversación", replyTo)
		}
		replyToArg = replyTo
	} else {
		replyToArg = nil
	}
	res, err := db.client.Execute(ctx, "INSERT INTO direct_messages (sender_id, recipient_id, body, note_id, reply_to) VALUES (?, ?, ?, ?, ?)", sender.ID, recipient.ID, body, noteIDArg, replyToArg)
	if err != nil {
		return DirectMessage{}, err
	}
	if res.Affected != 1 {
		return DirectMessage{}, errors.New("envío de DM sin efecto")
	}
	dm, found, err := db.GetDM(ctx, res.LastInsertID)
	if err != nil {
		return DirectMessage{}, err
	}
	if !found {
		return DirectMessage{}, errors.New("DM creado pero no encontrado")
	}
	dm.Sender = sender.Name
	dm.Recipient = recipient.Name
	return dm, nil
}

// ListInbox lista los DM recibidos por un usuario, con id > since,
// ordenados por id. limit <= 0 = 50, máx 50. Con unreadOnly,
// solo los que tienen read_at NULL. El conteo de no leídos se
// obtiene con CountUnreadDMs.
func (db *DB) ListInbox(ctx context.Context, recipientID, since int64, unreadOnly bool, limit int64) ([]DirectMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 50 {
		limit = 50
	}
	var res turso.Result
	var err error
	if unreadOnly {
		res, err = db.client.Query(ctx, "SELECT id, sender_id, recipient_id, body, note_id, reply_to, created_at, read_at FROM direct_messages WHERE recipient_id = ? AND id > ? AND read_at IS NULL ORDER BY id LIMIT ?", recipientID, since, limit)
	} else {
		res, err = db.client.Query(ctx, "SELECT id, sender_id, recipient_id, body, note_id, reply_to, created_at, read_at FROM direct_messages WHERE recipient_id = ? AND id > ? ORDER BY id LIMIT ?", recipientID, since, limit)
	}
	if err != nil {
		return nil, err
	}
	return db.scanDMs(ctx, res)
}

// ListConversation lista la conversación entre dos usuarios, con
// id > since, ordenada por id. limit <= 0 = 50, máx 50.
func (db *DB) ListConversation(ctx context.Context, me, other User, since int64, limit int64) ([]DirectMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 50 {
		limit = 50
	}
	res, err := db.client.Query(ctx, "SELECT id, sender_id, recipient_id, body, note_id, reply_to, created_at, read_at FROM direct_messages WHERE ((sender_id = ? AND recipient_id = ?) OR (sender_id = ? AND recipient_id = ?)) AND id > ? ORDER BY id LIMIT ?", me.ID, other.ID, other.ID, me.ID, since, limit)
	if err != nil {
		return nil, err
	}
	return db.scanDMs(ctx, res)
}

func (db *DB) scanDMs(ctx context.Context, res turso.Result) ([]DirectMessage, error) {
	dms := make([]DirectMessage, 0, len(res.Rows))
	for _, row := range res.Rows {
		dm, _, err := scanDM(row)
		if err != nil {
			return nil, err
		}
		dms = append(dms, dm)
	}
	// Resolver nombres de remitente y destinatario por id.
	// Son pocos por página (máx 50); una consulta por nombre
	// distinto basta y mantiene el código simple.
	names := map[int64]string{}
	for i := range dms {
		for _, id := range []int64{dms[i].SenderID, dms[i].RecipientID} {
			if _, ok := names[id]; !ok {
				u, found, err := db.FindUserByID(ctx, id)
				if err != nil {
					return nil, err
				}
				if found {
					names[id] = u.Name
				}
			}
		}
		dms[i].Sender = names[dms[i].SenderID]
		dms[i].Recipient = names[dms[i].RecipientID]
	}
	return dms, nil
}

// CountUnreadDMs cuenta los DM recibidos sin leer.
func (db *DB) CountUnreadDMs(ctx context.Context, recipientID int64) (int64, error) {
	res, err := db.client.Query(ctx, "SELECT COUNT(*) FROM direct_messages WHERE recipient_id = ? AND read_at IS NULL", recipientID)
	if err != nil {
		return 0, err
	}
	if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
		return 0, nil
	}
	return res.Rows[0][0].Int64()
}

// MarkDMRead marca un DM como leído (read_at = ahora). Solo el
// destinatario puede marcarlo; si ya estaba leído, no cambia nada
// y devuelve el DM tal como está.
func (db *DB) MarkDMRead(ctx context.Context, id, recipientID int64) (DirectMessage, error) {
	dm, found, err := db.GetDM(ctx, id)
	if err != nil {
		return DirectMessage{}, err
	}
	if !found {
		return DirectMessage{}, fmt.Errorf("mensaje directo con id %d no existe", id)
	}
	if dm.RecipientID != recipientID {
		return DirectMessage{}, errors.New("solo el destinatario puede marcar el mensaje como leído")
	}
	if dm.IsRead() {
		return db.fillDMNames(ctx, dm)
	}
	res, err := db.client.Execute(ctx, "UPDATE direct_messages SET read_at = datetime('now') WHERE id = ? AND recipient_id = ? AND read_at IS NULL", id, recipientID)
	if err != nil {
		return DirectMessage{}, err
	}
	if res.Affected != 1 {
		return DirectMessage{}, errors.New("no se pudo marcar el mensaje como leído")
	}
	dm, _, err = db.GetDM(ctx, id)
	if err != nil {
		return DirectMessage{}, err
	}
	return db.fillDMNames(ctx, dm)
}

// DeleteDM borra un DM por id. Solo un participante puede
// borrarlo (lo comprueba el llamador con el usuario del token;
// aquí se recibe ya el id del usuario autorizado). Las
// respuestas a ese DM se quedan, con reply_to anulado (NULL).
// Devuelve found=false si no existe.
func (db *DB) DeleteDM(ctx context.Context, id, userID int64) (bool, error) {
	dm, found, err := db.GetDM(ctx, id)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	if dm.SenderID != userID && dm.RecipientID != userID {
		return false, errors.New("solo un participante puede borrar el mensaje directo")
	}
	if _, err := db.client.Execute(ctx, "UPDATE direct_messages SET reply_to = NULL WHERE reply_to = ?", id); err != nil {
		return false, err
	}
	res, err := db.client.Execute(ctx, "DELETE FROM direct_messages WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

// ClearConversation vacía la conversación entre dos usuarios
// (ambos sentidos) y devuelve cuántos DMs borró. El llamador
// ya es uno de los dos (su token lo prueba); el otro debe
// existir, lo comprueba el CLI antes de llamar. Las respuestas
// no dejan huérfanos: una respuesta solo puede apuntar a un DM
// de la misma conversación (lo valida SendDM).
func (db *DB) ClearConversation(ctx context.Context, me, other User) (int64, error) {
	res, err := db.client.Execute(ctx, "DELETE FROM direct_messages WHERE ((sender_id = ? AND recipient_id = ?) OR (sender_id = ? AND recipient_id = ?))", me.ID, other.ID, other.ID, me.ID)
	if err != nil {
		return 0, err
	}
	return res.Affected, nil
}

func (db *DB) fillDMNames(ctx context.Context, dm DirectMessage) (DirectMessage, error) {
	if s, found, err := db.FindUserByID(ctx, dm.SenderID); err != nil {
		return DirectMessage{}, err
	} else if found {
		dm.Sender = s.Name
	}
	if r, found, err := db.FindUserByID(ctx, dm.RecipientID); err != nil {
		return DirectMessage{}, err
	} else if found {
		dm.Recipient = r.Name
	}
	return dm, nil
}
