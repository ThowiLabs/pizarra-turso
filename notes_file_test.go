// Tests de la tarea 06: diff y fusión a 3 bandas (puros) y el
// flujo checkout/checkin/diff/status con archivos .md.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiff_Lines(t *testing.T) {
	base := []string{"a", "b", "c"}
	other := []string{"a", "B", "c", "d"}
	diff := DiffLines(base, other)
	want := []DiffLine{{' ', "a"}, {'-', "b"}, {'+', "B"}, {' ', "c"}, {'+', "d"}}
	if len(diff) != len(want) {
		t.Fatalf("diff inesperado: %+v", diff)
	}
	for i := range want {
		if diff[i] != want[i] {
			t.Errorf("diff[%d]: got %+v, want %+v", i, diff[i], want[i])
		}
	}
	if len(DiffLines(nil, nil)) != 0 {
		t.Error("diff de dos vacíos debe ser vacío")
	}
	if len(DiffLines([]string{"x"}, nil)) != 1 || DiffLines([]string{"x"}, nil)[0].Op != '-' {
		t.Error("borrar la única línea debe dar un '-'")
	}
}

func TestDiff_Unified(t *testing.T) {
	if DiffUnified([]string{"a", "b"}, []string{"a", "b"}) != "" {
		t.Error("sin cambios el diff unificado debe ser vacío")
	}
	out := DiffUnified([]string{"a", "b", "c"}, []string{"a", "B", "c"})
	if !strings.Contains(out, "@@ -1,3 +1,3 @@") || !strings.Contains(out, "-b\n") || !strings.Contains(out, "+B\n") {
		t.Errorf("diff unificado inesperado: %q", out)
	}
}

func TestDiff_MergeLimpio(t *testing.T) {
	base := []string{"l1", "l2", "l3"}
	theirs := []string{"l1", "l2-cambiada", "l3"}
	mine := []string{"l1", "l2", "l3", "l4"}
	merged, conflict := Merge3(base, theirs, mine)
	if conflict {
		t.Error("cambios en líneas distintas no deben dar conflicto")
	}
	want := []string{"l1", "l2-cambiada", "l3", "l4"}
	if len(merged) != len(want) {
		t.Fatalf("fusión inesperada: %v", merged)
	}
	for i := range want {
		if merged[i] != want[i] {
			t.Errorf("fusión[%d]: got %q, want %q", i, merged[i], want[i])
		}
	}
}

func TestDiff_MergeMismoCambioSinConflicto(t *testing.T) {
	base := []string{"a", "b"}
	merged, conflict := Merge3(base, []string{"a", "B"}, []string{"a", "B"})
	if conflict || len(merged) != 2 || merged[1] != "B" {
		t.Errorf("mismo cambio en ambos lados debe fusionar sin conflicto: %v conflict=%v", merged, conflict)
	}
}

func TestDiff_MergeConflicto(t *testing.T) {
	base := []string{"l1", "l2", "l3"}
	merged, conflict := Merge3(base, []string{"l1", "X", "l3"}, []string{"l1", "Y", "l3"})
	if !conflict {
		t.Error("cambiar la misma línea de forma distinta debe dar conflicto")
	}
	joined := strings.Join(merged, "\n")
	for _, want := range []string{"<<<<<<< actual en Turso", "X", "=======", "Y", ">>>>>>> tu archivo", "l1", "l3"} {
		if !strings.Contains(joined, want) {
			t.Errorf("fusión con conflicto debe contener %q: %q", want, joined)
		}
	}
}

// checkoutFile baja la nota a un archivo temporal y devuelve su ruta.
func checkoutFile(t *testing.T, srvURL, tok, dir string) string {
	t.Helper()
	base := append(mockArgs(srvURL), "--auth-token", tok)
	path := filepath.Join(dir, "nota.md")
	out, err := captureRun(t, append(base, "note", "checkout", "--id", "1", "--out", path))
	if err != nil {
		t.Fatalf("checkout: %v (stdout %q)", err, out)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("checkout no escribió el archivo: %v", err)
	}
	return path
}

func TestCheckin_SinCambiosYModificada(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok, _ := setupNote(t, srv.URL, "Nota 1", "línea uno\nlínea dos")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	dir := t.TempDir()
	path := checkoutFile(t, srv.URL, tok, dir)
	// Sin tocar el archivo: sin cambios, sigue en v1.
	out, err := captureRun(t, append(base, "note", "checkin", path))
	if err != nil {
		t.Fatalf("checkin sin cambios: %v (stdout %q)", err, out)
	}
	if !strings.Contains(out, "sin cambios") {
		t.Errorf("se esperaba 'sin cambios', got %q", out)
	}
	// Editar el archivo y subir: v2.
	data, _ := os.ReadFile(path)
	text := strings.Replace(string(data), "línea dos", "línea dos editada", 1)
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	out, err = captureRunJSON(t, append(base, "--json", "note", "checkin", path))
	if err != nil {
		t.Fatalf("checkin modificado: %v (stdout %q)", err, out)
	}
	var n noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &n); err != nil {
		t.Fatalf("checkin JSON: %v", err)
	}
	if n.Version != 2 || n.Body != "línea uno\nlínea dos editada" {
		t.Errorf("checkin inesperado: %+v", n)
	}
	// Checkout sin --force sobre un archivo que existe es error.
	if _, err := captureRun(t, append(base, "note", "checkout", "--id", "1", "--out", path)); err == nil {
		t.Error("checkout sobre archivo existente sin --force debe fallar")
	}
}

func TestCheckin_BloqueadoPorConflictoYDiff(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok, _ := setupNote(t, srv.URL, "Nota 1", "línea uno\nlínea dos\nlínea tres")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	dir := t.TempDir()
	path := checkoutFile(t, srv.URL, tok, dir)
	// Otro agente cambia la nota (v2).
	if _, err := captureRun(t, append(base, "note", "edit", "--id", "1", "--old", "línea dos", "--new", "línea dos de otro")); err != nil {
		t.Fatalf("edit de otro: %v", err)
	}
	// Editar el archivo local en otra línea y subir: bloqueado, con diff.
	data, _ := os.ReadFile(path)
	text := strings.Replace(string(data), "línea tres", "línea tres mía", 1)
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := captureRun(t, append(base, "note", "checkin", path))
	if err == nil {
		t.Fatal("checkin con conflicto debe fallar")
	}
	if !strings.Contains(out, "-línea dos") || !strings.Contains(out, "+línea dos de otro") {
		t.Errorf("el diff debe mostrar el cambio de otro: %q", out)
	}
	if !strings.Contains(out, "+línea tres mía") {
		t.Errorf("el diff debe mostrar mi cambio: %q", out)
	}
	// La nota sigue en v2, sin mi cambio.
	out, err = captureRunJSON(t, append(base, "--json", "note", "get", "--id", "1"))
	if err != nil {
		t.Fatalf("note get: %v", err)
	}
	var n noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &n); err != nil {
		t.Fatalf("note get JSON: %v", err)
	}
	if n.Version != 2 || strings.Contains(n.Body, "mía") {
		t.Errorf("la subida bloqueada no debe escribir: %+v", n)
	}
	// note diff muestra lo mismo sin subir; status dice en conflicto.
	out, err = captureRun(t, append(base, "note", "diff", "--id", "1", "--file", path))
	if err != nil {
		t.Fatalf("note diff: %v", err)
	}
	if !strings.Contains(out, "línea dos de otro") {
		t.Errorf("note diff debe mostrar el cambio de otro: %q", out)
	}
	out, err = captureRun(t, append(base, "note", "status", "--id", "1", "--file", path))
	if err != nil {
		t.Fatalf("note status: %v", err)
	}
	if !strings.Contains(out, "en conflicto") {
		t.Errorf("status debe ser 'en conflicto', got %q", out)
	}
}

func TestCheckin_MergeLimpioYConflicto(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok, _ := setupNote(t, srv.URL, "Nota 1", "línea uno\nlínea dos\nlínea tres")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	dir := t.TempDir()
	// --- Fusión limpia: otro cambia la línea dos, yo la tres.
	path := checkoutFile(t, srv.URL, tok, dir)
	captureRun(t, append(base, "note", "edit", "--id", "1", "--old", "línea dos", "--new", "línea dos de otro"))
	data, _ := os.ReadFile(path)
	text := strings.Replace(string(data), "línea tres", "línea tres mía", 1)
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := captureRun(t, append(base, "note", "checkin", "--merge", path))
	if err != nil {
		t.Fatalf("checkin --merge limpio: %v (stdout %q)", err, out)
	}
	if !strings.Contains(out, "fusionada") {
		t.Errorf("se esperaba 'fusionada', got %q", out)
	}
	out, err = captureRunJSON(t, append(base, "--json", "note", "get", "--id", "1"))
	if err != nil {
		t.Fatalf("note get: %v", err)
	}
	var n noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &n); err != nil {
		t.Fatalf("note get JSON: %v", err)
	}
	if n.Version != 3 || n.Body != "línea uno\nlínea dos de otro\nlínea tres mía" {
		t.Errorf("fusión limpia inesperada: %+v", n)
	}
	// --- Fusión con conflicto: otro cambia la línea dos, yo también.
	path2 := filepath.Join(dir, "nota2.md")
	if _, err := captureRun(t, append(base, "note", "checkout", "--id", "1", "--out", path2)); err != nil {
		t.Fatalf("checkout 2: %v", err)
	}
	captureRun(t, append(base, "note", "edit", "--id", "1", "--old", "línea dos de otro", "--new", "línea dos de otro 2"))
	data, _ = os.ReadFile(path2)
	text = strings.Replace(string(data), "línea dos de otro", "línea dos mía", 1)
	if err := os.WriteFile(path2, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	out, err = captureRun(t, append(base, "note", "checkin", "--merge", path2))
	if err == nil {
		t.Fatal("fusión con conflicto debe fallar")
	}
	if !strings.Contains(out, "<<<<<<< actual en Turso") || !strings.Contains(out, ">>>>>>> tu archivo") {
		t.Errorf("la fusión con conflicto debe devolver marcas: %q", out)
	}
}

func TestCheckin_DownloadNewYForce(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok, _ := setupNote(t, srv.URL, "Nota 1", "original")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	dir := t.TempDir()
	path := checkoutFile(t, srv.URL, tok, dir)
	captureRun(t, append(base, "note", "edit", "--id", "1", "--old", "original", "--new", "de otro"))
	// --download-new: baja la actual a nota.nueva.md sin tocar mi archivo.
	out, err := captureRun(t, append(base, "note", "checkin", "--download-new", path))
	if err != nil {
		t.Fatalf("checkin --download-new: %v (stdout %q)", err, out)
	}
	newPath := filepath.Join(dir, "nota.nueva.md")
	data, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatalf("no se bajó la versión nueva: %v", err)
	}
	if !strings.Contains(string(data), "de otro") || !strings.Contains(string(data), "version: 2") {
		t.Errorf("la versión nueva debe ser la actual v2: %q", string(data))
	}
	// --force sin --yes es error; con --yes reemplaza.
	data, _ = os.ReadFile(path)
	text := strings.Replace(string(data), "original", "mía a la fuerza", 1)
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := captureRun(t, append(base, "note", "checkin", "--force", path)); err == nil {
		t.Error("--force sin --yes debe fallar")
	}
	out, err = captureRun(t, append(base, "note", "checkin", "--force", "--yes", path))
	if err != nil {
		t.Fatalf("checkin --force --yes: %v (stdout %q)", err, out)
	}
	if !strings.Contains(out, "reemplazada") {
		t.Errorf("se esperaba 'reemplazada', got %q", out)
	}
}

func TestFrontmatter_RoundTripEInvalido(t *testing.T) {
	n := Note{ID: 7, BoardID: 2, Title: "Título: con dos puntos", Body: "cuerpo\ncon varias líneas", Author: "agente-ejemplo", CreatedAt: "2026-12-04 00:00:00", Version: 3, UpdatedAt: "2026-12-04 00:00:01", UpdatedBy: "agente-ejemplo", ContentHash: noteHash("Título: con dos puntos", "cuerpo\ncon varias líneas")}
	fm, body, err := parseNoteFile([]byte(formatNoteFile(n)))
	if err != nil {
		t.Fatalf("round-trip: %v", err)
	}
	if fm.ID != 7 || fm.BoardID != 2 || fm.Version != 3 || fm.Title != n.Title || fm.ContentHash != n.ContentHash || body != n.Body {
		t.Errorf("round-trip inesperado: %+v body=%q", fm, body)
	}
	for _, bad := range []string{
		"sin frontmatter",
		"---\nid: 1\nversion: 1\ntitle: X\n---\ncuerpo",
		"---\nid: 1\nversion: 1\ncontent_hash: no-es-hash\ntitle: X\n---\ncuerpo",
		"---\nid: 0\nversion: 1\ncontent_hash: " + strings.Repeat("a", 64) + "\ntitle: X\n---\ncuerpo",
	} {
		if _, _, err := parseNoteFile([]byte(bad)); err == nil {
			t.Errorf("frontmatter inválido debe fallar: %q", bad)
		}
	}
	// checkin con archivo sin frontmatter es error, no adivina.
	srv := newMockServer(t)
	defer srv.Close()
	tok, _ := setupNote(t, srv.URL, "Nota 1", "cuerpo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	badPath := filepath.Join(t.TempDir(), "mala.md")
	if err := os.WriteFile(badPath, []byte("solo texto"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := captureRun(t, append(base, "note", "checkin", badPath)); err == nil {
		t.Error("checkin sin frontmatter debe fallar")
	}
}

func TestStatus_LimpiaYModificada(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok, _ := setupNote(t, srv.URL, "Nota 1", "cuerpo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	dir := t.TempDir()
	path := checkoutFile(t, srv.URL, tok, dir)
	out, err := captureRun(t, append(base, "note", "status", "--id", "1", "--file", path))
	if err != nil {
		t.Fatalf("status limpia: %v", err)
	}
	if !strings.Contains(out, "limpia") {
		t.Errorf("status debe ser 'limpia', got %q", out)
	}
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), "cuerpo", "cuerpo editado", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	out, err = captureRun(t, append(base, "note", "status", "--id", "1", "--file", path))
	if err != nil {
		t.Fatalf("status modificada: %v", err)
	}
	if !strings.Contains(out, "modificada") {
		t.Errorf("status debe ser 'modificada', got %q", out)
	}
}
