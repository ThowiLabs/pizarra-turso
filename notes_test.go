// Tests de la tarea 05: edición quirúrgica, búsqueda, historial
// y restauración de notas. Usan el mock de Turso con estado.

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// setupNote crea tablero y nota por CLI y devuelve el token y el id.
func setupNote(t *testing.T, srvURL, title, body string) (string, int64) {
	t.Helper()
	tok := registerAgent(t, srvURL, "agente-ejemplo")
	base := append(mockArgs(srvURL), "--auth-token", tok)
	out, err := captureRunJSON(t, append(base, "--json", "board", "create", "--name", "general"))
	if err != nil {
		t.Fatalf("board create: %v", err)
	}
	var b boardOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &b); err != nil {
		t.Fatalf("board create JSON: %v", err)
	}
	out, err = captureRunJSON(t, append(base, "--json", "note", "add", "--board-id", "1", "--title", title, "--body", body))
	if err != nil {
		t.Fatalf("note add: %v (stdout %q)", err, out)
	}
	var n noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &n); err != nil {
		t.Fatalf("note add JSON: %v", err)
	}
	if n.Version != 1 || n.ContentHash == "" {
		t.Fatalf("nota nueva debe nacer en v1 con hash: %+v", n)
	}
	return tok, n.ID
}

func TestNote_GetYListSinCuerposPorDefecto(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok, id := setupNote(t, srv.URL, "Nota 1", "cuerpo largo que no debe salir en list")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	// get sí trae el cuerpo.
	out, err := captureRunJSON(t, append(base, "--json", "note", "get", "--id", "1"))
	if err != nil {
		t.Fatalf("note get: %v", err)
	}
	var n noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &n); err != nil {
		t.Fatalf("note get JSON: %v", err)
	}
	if n.ID != id || n.Body != "cuerpo largo que no debe salir en list" || n.Version != 1 {
		t.Errorf("note get inesperado: %+v", n)
	}
	// list por defecto: sin campo body en el JSON.
	out, err = captureRunJSON(t, append(base, "--json", "note", "list", "--board-id", "1"))
	if err != nil {
		t.Fatalf("note list: %v", err)
	}
	if strings.Contains(out, "cuerpo largo") {
		t.Errorf("list por defecto no debe traer cuerpos: %q", out)
	}
	var brief []noteBriefOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &brief); err != nil {
		t.Fatalf("note list JSON: %v", err)
	}
	if len(brief) != 1 || brief[0].Title != "Nota 1" || brief[0].Version != 1 {
		t.Errorf("list breve inesperado: %+v", brief)
	}
	// list --fields all sí trae el cuerpo.
	out, err = captureRunJSON(t, append(base, "--json", "note", "list", "--board-id", "1", "--fields", "all"))
	if err != nil {
		t.Fatalf("note list all: %v", err)
	}
	if !strings.Contains(out, "cuerpo largo") {
		t.Errorf("list --fields all debe traer cuerpos: %q", out)
	}
	// --fields inválido es error.
	if _, err := captureRun(t, append(base, "note", "list", "--board-id", "1", "--fields", "todo")); err == nil {
		t.Error("--fields inválido debe ser error")
	}
}

func TestNote_EditSinCoincidenciaYMultiples(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok, _ := setupNote(t, srv.URL, "Nota 1", "manzana pera manzana")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	// Sin coincidencia.
	if _, err := captureRun(t, append(base, "note", "edit", "--id", "1", "--old", "kiwi", "--new", "uva")); err == nil {
		t.Error("editar texto inexistente debe fallar")
	} else if !strings.Contains(err.Error(), "no encontrado") {
		t.Errorf("error esperado 'no encontrado', got %v", err)
	}
	// Varias coincidencias sin --replace-all.
	if _, err := captureRun(t, append(base, "note", "edit", "--id", "1", "--old", "manzana", "--new", "uva")); err == nil {
		t.Error("varias coincidencias sin --replace-all deben fallar")
	} else if !strings.Contains(err.Error(), "2 veces") {
		t.Errorf("error esperado '2 veces', got %v", err)
	}
	// Con --replace-all: las dos, versión 2.
	out, err := captureRunJSON(t, append(base, "--json", "note", "edit", "--id", "1", "--old", "manzana", "--new", "uva", "--replace-all"))
	if err != nil {
		t.Fatalf("note edit replace-all: %v", err)
	}
	var n noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &n); err != nil {
		t.Fatalf("note edit JSON: %v", err)
	}
	if n.Version != 2 || n.Body != "uva pera uva" {
		t.Errorf("edición inesperada: %+v", n)
	}
	// Solo título.
	out, err = captureRunJSON(t, append(base, "--json", "note", "edit", "--id", "1", "--title", "Nota nueva"))
	if err != nil {
		t.Fatalf("note edit título: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &n); err != nil {
		t.Fatalf("note edit título JSON: %v", err)
	}
	if n.Version != 3 || n.Title != "Nota nueva" || n.Body != "uva pera uva" {
		t.Errorf("edición de título inesperada: %+v", n)
	}
	// Sin --auth-token es error.
	if _, err := captureRun(t, append(mockArgs(srv.URL), "note", "edit", "--id", "1", "--old", "uva", "--new", "kiwi")); err == nil {
		t.Error("editar sin --auth-token debe fallar")
	}
}

func TestNote_EditBloqueoOptimista(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	db, err := OpenDB(context.Background(), Config{URL: srv.URL, Token: "token-de-prueba"})
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	ctx := context.Background()
	b, err := db.CreateBoard(ctx, "general")
	if err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}
	n, err := db.AddNote(ctx, b.ID, "Nota 1", "cuerpo", "agente-ejemplo")
	if err != nil {
		t.Fatalf("AddNote: %v", err)
	}
	// Primera edición con la versión leída: OK.
	if _, err := db.EditNote(ctx, n.ID, n.Title, "cuerpo nuevo", "agente-ejemplo", n.Version, "edit"); err != nil {
		t.Fatalf("primera edición: %v", err)
	}
	// Segunda edición con la versión vieja (carrera): debe fallar.
	if _, err := db.EditNote(ctx, n.ID, n.Title, "cuerpo viejo", "agente-ejemplo", n.Version, "edit"); err == nil {
		t.Error("editar con versión vieja debe fallar (bloqueo optimista)")
	} else if !strings.Contains(err.Error(), "cambió") {
		t.Errorf("error esperado 'cambió', got %v", err)
	}
	// La nota quedó con el primer cambio, en v2.
	after, _, err := db.GetNote(ctx, n.ID)
	if err != nil {
		t.Fatalf("GetNote: %v", err)
	}
	if after.Body != "cuerpo nuevo" || after.Version != 2 {
		t.Errorf("nota inesperada tras la carrera: %+v", after)
	}
}

func TestNote_SearchGlobalPorTableroYPorNota(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	captureRunJSON(t, append(base, "--json", "board", "create", "--name", "general"))
	captureRunJSON(t, append(base, "--json", "board", "create", "--name", "otro"))
	captureRun(t, append(base, "note", "add", "--board-id", "1", "--title", "Tarea alfa", "--body", "comprar manzanas"))
	captureRun(t, append(base, "note", "add", "--board-id", "2", "--title", "Tarea beta", "--body", "vender manzanas y peras"))
	captureRun(t, append(base, "note", "add", "--board-id", "1", "--title", "Sin relación", "--body", "nada que ver"))
	// Global: 2 coincidencias, sin cuerpos completos.
	out, err := captureRunJSON(t, append(base, "--json", "note", "search", "manzanas"))
	if err != nil {
		t.Fatalf("search global: %v", err)
	}
	var res []noteSearchOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); err != nil {
		t.Fatalf("search JSON: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("se esperaban 2 coincidencias globales, got %+v", res)
	}
	for _, r := range res {
		if !strings.Contains(strings.ToLower(r.Snippet), "manzana") {
			t.Errorf("snippet debe contener la palabra: %+v", r)
		}
	}
	// Por tablero 1: solo 1.
	out, err = captureRunJSON(t, append(base, "--json", "note", "search", "--board-id", "1", "manzanas"))
	if err != nil {
		t.Fatalf("search tablero: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); err != nil {
		t.Fatalf("search tablero JSON: %v", err)
	}
	if len(res) != 1 || res[0].BoardID != 1 {
		t.Errorf("search por tablero inesperado: %+v", res)
	}
	// Dentro de la nota 2: solo su fragmento.
	out, err = captureRunJSON(t, append(base, "--json", "note", "search", "--note-id", "2", "peras"))
	if err != nil {
		t.Fatalf("search nota: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); err != nil {
		t.Fatalf("search nota JSON: %v", err)
	}
	if len(res) != 1 || res[0].ID != 2 {
		t.Errorf("search por nota inesperado: %+v", res)
	}
	// Sin palabra es error; sin coincidencias, array vacío.
	if _, err := captureRun(t, append(base, "note", "search")); err == nil {
		t.Error("search sin palabra debe fallar")
	}
	out, err = captureRunJSON(t, append(base, "--json", "note", "search", "kiwi"))
	if err != nil {
		t.Fatalf("search sin resultados: %v", err)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("sin coincidencias debe ser [], got %q", out)
	}
}

func TestNote_HistoryYRestore(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok, _ := setupNote(t, srv.URL, "Nota 1", "versión uno")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	captureRun(t, append(base, "note", "edit", "--id", "1", "--old", "uno", "--new", "dos"))
	captureRun(t, append(base, "note", "edit", "--id", "1", "--old", "dos", "--new", "tres"))
	// Historial: v1 y v2, sin cuerpos por defecto.
	out, err := captureRunJSON(t, append(base, "--json", "note", "history", "--id", "1"))
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	var hist []noteHistoryOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &hist); err != nil {
		t.Fatalf("history JSON: %v", err)
	}
	if len(hist) != 2 || hist[0].Version != 1 || hist[1].Version != 2 || hist[1].ChangeType != "edit" {
		t.Errorf("historial inesperado: %+v", hist)
	}
	if hist[0].Body != "" {
		t.Error("history sin --with-body no debe traer cuerpos")
	}
	// Con --with-body, la v1 trae "versión uno".
	out, err = captureRunJSON(t, append(base, "--json", "note", "history", "--id", "1", "--with-body"))
	if err != nil {
		t.Fatalf("history con cuerpo: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &hist); err != nil {
		t.Fatalf("history con cuerpo JSON: %v", err)
	}
	if hist[0].Body != "versión uno" {
		t.Errorf("v1 con cuerpo inesperada: %+v", hist[0])
	}
	// Restaurar v1 sin --yes es error; con --yes, nueva v4 con el cuerpo viejo.
	if _, err := captureRun(t, append(base, "note", "restore", "--id", "1", "--version", "1")); err == nil {
		t.Error("restore sin --yes debe fallar")
	}
	out, err = captureRunJSON(t, append(base, "--json", "note", "restore", "--id", "1", "--version", "1", "--yes"))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	var n noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &n); err != nil {
		t.Fatalf("restore JSON: %v", err)
	}
	if n.Version != 4 || n.Body != "versión uno" {
		t.Errorf("restauración inesperada: %+v", n)
	}
	// El historial ahora tiene v3 (la versión anterior a la restauración).
	out, err = captureRunJSON(t, append(base, "--json", "note", "history", "--id", "1"))
	if err != nil {
		t.Fatalf("history tras restore: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &hist); err != nil {
		t.Fatalf("history tras restore JSON: %v", err)
	}
	if len(hist) != 3 || hist[2].Version != 3 || hist[2].ChangeType != "restore" {
		t.Errorf("historial tras restore inesperado: %+v", hist)
	}
	// Versión inexistente es error.
	if _, err := captureRun(t, append(base, "note", "restore", "--id", "1", "--version", "99", "--yes")); err == nil {
		t.Error("restaurar una versión inexistente debe fallar")
	}
}

func TestMigration_NotesVersioning(t *testing.T) {
	db := newMockDB()
	// Nota vieja, sin hash ni versión (como la dejaría el esquema anterior).
	db.boards[1] = &mockBoard{id: 1, name: "general", createdAt: "2026-12-04 00:00:00"}
	db.boardsByName["general"] = 1
	db.notes[1] = &mockNote{id: 1, boardID: 1, title: "Vieja", body: "cuerpo viejo", author: "agente-ejemplo", createdAt: "2026-12-04 00:00:00", version: 0, hash: ""}
	db.nextNote = 2
	srv := newMockServerWithDB(t, db)
	defer srv.Close()
	opened, err := OpenDB(context.Background(), Config{URL: srv.URL, Token: "token-de-prueba"})
	if err != nil {
		t.Fatalf("OpenDB con nota vieja: %v", err)
	}
	n, found, err := opened.GetNote(context.Background(), 1)
	if err != nil || !found {
		t.Fatalf("GetNote tras migración: %v found=%v", err, found)
	}
	if n.Version != 1 || n.UpdatedBy != "agente-ejemplo" || n.UpdatedAt != "2026-12-04 00:00:00" {
		t.Errorf("backfill inesperado: %+v", n)
	}
	if n.ContentHash != noteHash("Vieja", "cuerpo viejo") {
		t.Errorf("hash no calculado en backfill: %q", n.ContentHash)
	}
	hist, err := opened.ListNoteHistory(context.Background(), 1, false)
	if err != nil {
		t.Fatalf("ListNoteHistory tras migración: %v", err)
	}
	if len(hist) != 1 || hist[0].Version != 1 || hist[0].ChangeType != "created" {
		t.Errorf("historial de backfill inesperado: %+v", hist)
	}
	// Segunda apertura: idempotente, no duplica el historial.
	opened2, err := OpenDB(context.Background(), Config{URL: srv.URL, Token: "token-de-prueba"})
	if err != nil {
		t.Fatalf("segunda OpenDB: %v", err)
	}
	hist, err = opened2.ListNoteHistory(context.Background(), 1, false)
	if err != nil {
		t.Fatalf("ListNoteHistory segunda vez: %v", err)
	}
	if len(hist) != 1 {
		t.Errorf("la migración debe ser idempotente, historial: %+v", hist)
	}
}
