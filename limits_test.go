// Tests de la tarea 07: --last/--limit en chat y DM, y que
// board list nunca trae cuerpos de notas.

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func sendChat(t *testing.T, base []string, bodies ...string) {
	t.Helper()
	for _, b := range bodies {
		if _, err := captureRun(t, append(base, "chat", "send", "--body", b)); err != nil {
			t.Fatalf("chat send %q: %v", b, err)
		}
	}
}

func chatListJSON(t *testing.T, base []string, extra ...string) []messageOut {
	t.Helper()
	args := append(append([]string{}, base...), "--json", "chat", "list")
	args = append(args, extra...)
	out, err := captureRunJSON(t, args)
	if err != nil {
		t.Fatalf("chat list %v: %v (stdout %q)", extra, err, out)
	}
	var msgs []messageOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil {
		t.Fatalf("chat list JSON %v: %v", extra, err)
	}
	return msgs
}

func TestChatList_LastYLimit(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	sendChat(t, base, "uno", "dos", "tres", "cuatro", "cinco")
	// --last 2: solo los dos últimos, en orden cronológico.
	msgs := chatListJSON(t, base, "--last", "2")
	if len(msgs) != 2 || msgs[0].Body != "cuatro" || msgs[1].Body != "cinco" {
		t.Errorf("--last 2 inesperado: %+v", msgs)
	}
	// --limit 2: solo los dos primeros.
	msgs = chatListJSON(t, base, "--limit", "2")
	if len(msgs) != 2 || msgs[0].Body != "uno" || msgs[1].Body != "dos" {
		t.Errorf("--limit 2 inesperado: %+v", msgs)
	}
	// --last 5: todos, en orden.
	msgs = chatListJSON(t, base, "--last", "5")
	if len(msgs) != 5 || msgs[0].Body != "uno" || msgs[4].Body != "cinco" {
		t.Errorf("--last 5 inesperado: %+v", msgs)
	}
	// --last con --since: últimos 2 de los id > 2 (tres, cuatro, cinco).
	msgs = chatListJSON(t, base, "--last", "2", "--since", "2")
	if len(msgs) != 2 || msgs[0].Body != "cuatro" || msgs[1].Body != "cinco" {
		t.Errorf("--last 2 --since 2 inesperado: %+v", msgs)
	}
	// Valores fuera de rango y combinación son error.
	// (--last 0 es como no pasarlo: sin límite de últimos.)
	for _, extra := range [][]string{{"--last", "51"}, {"--limit", "51"}, {"--last", "1", "--limit", "1"}} {
		if _, err := captureRun(t, append(append([]string{}, base...), append([]string{"chat", "list"}, extra...)...)); err == nil {
			t.Errorf("chat list %v debe fallar", extra)
		}
	}
}

func TestDM_InboxYListLimit(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tokA := registerAgent(t, srv.URL, "agente-a")
	tokB := registerAgent(t, srv.URL, "agente-b")
	baseA := append(mockArgs(srv.URL), "--auth-token", tokA)
	baseB := append(mockArgs(srv.URL), "--auth-token", tokB)
	for i := 1; i <= 3; i++ {
		if _, err := captureRun(t, append(baseA, "dm", "send", "--to", "agente-b", "--body", fmt.Sprintf("dm %d", i))); err != nil {
			t.Fatalf("dm send %d: %v", i, err)
		}
	}
	dmList := func(base []string, extra ...string) []dmOut {
		args := append(append([]string{}, base...), "--json")
		args = append(args, extra...)
		out, err := captureRunJSON(t, args)
		if err != nil {
			t.Fatalf("dm %v: %v", extra, err)
		}
		var dms []dmOut
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &dms); err != nil {
			t.Fatalf("dm JSON %v: %v", extra, err)
		}
		return dms
	}
	// inbox --limit 2: solo los dos primeros.
	dms := dmList(baseB, "dm", "inbox", "--limit", "2")
	if len(dms) != 2 || dms[0].Body != "dm 1" || dms[1].Body != "dm 2" {
		t.Errorf("dm inbox --limit 2 inesperado: %+v", dms)
	}
	// inbox --unread --limit 1: solo el primero no leído.
	dms = dmList(baseB, "dm", "inbox", "--unread", "--limit", "1")
	if len(dms) != 1 || dms[0].Body != "dm 1" {
		t.Errorf("dm inbox --unread --limit 1 inesperado: %+v", dms)
	}
	// list --with --limit 1: solo el primero de la conversación.
	dms = dmList(baseB, "dm", "list", "--with", "agente-a", "--limit", "1")
	if len(dms) != 1 || dms[0].Body != "dm 1" {
		t.Errorf("dm list --limit 1 inesperado: %+v", dms)
	}
	// --limit fuera de rango es error.
	if _, err := captureRun(t, append(baseB, "dm", "inbox", "--limit", "51")); err == nil {
		t.Error("dm inbox --limit 51 debe fallar")
	}
}

func TestBoardList_SinCuerpos(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(base, "board", "create", "--name", "general")); err != nil {
		t.Fatalf("board create: %v", err)
	}
	if _, err := captureRun(t, append(base, "note", "add", "--board-id", "1", "--title", "Nota secreta", "--body", "CUERPOQUE-NO-DEBE-SALIR-EN-BOARD-LIST")); err != nil {
		t.Fatalf("note add: %v", err)
	}
	out, err := captureRunJSON(t, append(base, "--json", "board", "list"))
	if err != nil {
		t.Fatalf("board list: %v", err)
	}
	if strings.Contains(out, "CUERPOQUE-NO-DEBE-SALIR-EN-BOARD-LIST") || strings.Contains(out, "Nota secreta") {
		t.Errorf("board list no debe traer cuerpos ni títulos de notas: %q", out)
	}
	if !strings.Contains(out, "general") {
		t.Errorf("board list debe traer el nombre del tablero: %q", out)
	}
}
