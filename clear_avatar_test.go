// Tests de la tarea 09: vaciar chats (chat clear, dm clear) y
// foto de perfil (user avatar / user profile, formato gz64:).
// Todo contra el mock de Turso, sin credenciales ni red.

package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// png1x1 es un PNG 1x1 transparente, generado como dato de
// prueba, no una foto real.
const png1x1B64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8Xw8AAwMCAO+ip1sAAAAASUVORK5CYII="

func png1x1(t *testing.T) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(png1x1B64)
	if err != nil {
		t.Fatalf("PNG de prueba inválido: %v", err)
	}
	return raw
}

func chatCount(t *testing.T, base []string) int {
	t.Helper()
	out, err := captureRunJSON(t, append(base, "--json", "chat", "list", "--all"))
	if err != nil {
		t.Fatalf("chat list --all: %v", err)
	}
	var msgs []messageOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil {
		t.Fatalf("chat list JSON: %q: %v", out, err)
	}
	return len(msgs)
}

func TestAvatar_EncodeDecode(t *testing.T) {
	raw := png1x1(t)
	enc, err := EncodeAvatar(raw)
	if err != nil {
		t.Fatalf("EncodeAvatar PNG: %v", err)
	}
	if !strings.HasPrefix(enc, "gz64:") {
		t.Errorf("el formato guardado debe empezar por gz64:, got %.10s", enc)
	}
	dec, format, err := DecodeAvatar(enc)
	if err != nil {
		t.Fatalf("DecodeAvatar: %v", err)
	}
	if format != "png" || string(dec) != string(raw) {
		t.Errorf("roundtrip: format %q, bytes iguales: %v", format, string(dec) == string(raw))
	}
	if has, n, f := AvatarInfo(enc); !has || n != int64(len(raw)) || f != "png" {
		t.Errorf("AvatarInfo: has %v, bytes %d, format %q", has, n, f)
	}
	if has, _, _ := AvatarInfo(""); has {
		t.Error("AvatarInfo vacío debe ser has=false")
	}
	// Valor corrupto: no rompe el perfil, se reporta sin datos.
	if has, n, f := AvatarInfo("gz64:!!!"); !has || n != 0 || f != "" {
		t.Errorf("AvatarInfo corrupto: has %v, bytes %d, format %q", has, n, f)
	}
	for _, bad := range [][]byte{
		{},
		[]byte("esto no es una imagen"),
		[]byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"),
		append([]byte("GIF87a"), make([]byte, maxAvatarBytes)...),
	} {
		if _, err := EncodeAvatar(bad); err == nil {
			t.Errorf("EncodeAvatar debe rechazar %d bytes que empiezan por %q", len(bad), string(bad[:min(10, len(bad))]))
		}
	}
	if _, _, err := DecodeAvatar("base64-plano-sin-prefijo"); err == nil {
		t.Error("DecodeAvatar debe rechazar un valor sin prefijo gz64:")
	}
	if _, _, err := DecodeAvatar("gz64:!!!"); err == nil {
		t.Error("DecodeAvatar debe rechazar base64 inválido")
	}
}

func TestClearChat_GlobalBoardAll(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	run := func(args ...string) {
		t.Helper()
		if _, err := captureRun(t, append(base, args...)); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	run("board", "create", "--name", "general")
	run("note", "add", "--board-id", "1", "--title", "Nota 1", "--body", "cuerpo", "--author", "agente-ejemplo")
	run("chat", "send", "--body", "global 1")
	run("chat", "send", "--body", "global 2")
	run("chat", "send", "--board-id", "1", "--body", "pizarra 1")
	run("chat", "send", "--board-id", "1", "--body", "pizarra 2")
	if n := chatCount(t, base); n != 4 {
		t.Fatalf("antes de vaciar deben ser 4 mensajes, got %d", n)
	}
	// Sin --yes no se vacía nada.
	if _, err := captureRun(t, append(base, "chat", "clear", "--global")); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("chat clear sin --yes debe fallar con --yes, got %v", err)
	}
	// Sin ámbito, o con dos, es error.
	for _, args := range [][]string{
		{"chat", "clear", "--yes"},
		{"chat", "clear", "--global", "--all", "--yes"},
		{"chat", "clear", "--board-id", "99", "--yes"},
	} {
		if _, err := captureRun(t, append(base, args...)); err == nil {
			t.Errorf("chat clear %v debe fallar", args)
		}
	}
	// Sin token también falla.
	if _, err := captureRun(t, append(mockArgs(srv.URL), "chat", "clear", "--global", "--yes")); err == nil {
		t.Error("chat clear sin --auth-token debe fallar")
	}
	// Vaciar la pizarra: solo sus 2 mensajes; el global y la nota quedan.
	out, err := captureRunJSON(t, append(base, "--json", "chat", "clear", "--board-id", "1", "--yes"))
	if err != nil {
		t.Fatalf("chat clear board: %v", err)
	}
	var cleared clearOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &cleared); err != nil || !cleared.Cleared || cleared.Scope != "board" || cleared.Deleted != 2 {
		t.Fatalf("chat clear board JSON: %q err %v", out, err)
	}
	if n := chatCount(t, base); n != 2 {
		t.Fatalf("tras vaciar la pizarra deben quedar 2 globales, got %d", n)
	}
	out, err = captureRunJSON(t, append(base, "--json", "note", "list", "--board-id", "1"))
	if err != nil {
		t.Fatalf("note list tras chat clear: %v", err)
	}
	var notes []noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &notes); err != nil || len(notes) != 1 {
		t.Fatalf("la nota debe seguir tras vaciar el chat: %q", out)
	}
	// Vaciar el global: 0 mensajes.
	out, err = captureRunJSON(t, append(base, "--json", "chat", "clear", "--global", "--yes"))
	if err != nil {
		t.Fatalf("chat clear global: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &cleared); err != nil || cleared.Scope != "global" || cleared.Deleted != 2 {
		t.Fatalf("chat clear global JSON: %q err %v", out, err)
	}
	if n := chatCount(t, base); n != 0 {
		t.Fatalf("tras vaciar el global deben quedar 0, got %d", n)
	}
	// Vaciar todo (--all) con mensajes nuevos en ambos ámbitos.
	run("chat", "send", "--body", "global nuevo")
	run("chat", "send", "--board-id", "1", "--body", "pizarra nueva")
	out, err = captureRunJSON(t, append(base, "--json", "chat", "clear", "--all", "--yes"))
	if err != nil {
		t.Fatalf("chat clear --all: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &cleared); err != nil || cleared.Scope != "all" || cleared.Deleted != 2 {
		t.Fatalf("chat clear --all JSON: %q err %v", out, err)
	}
	if n := chatCount(t, base); n != 0 {
		t.Fatalf("tras chat clear --all deben quedar 0, got %d", n)
	}
}

func TestClearDM_Conversation(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tokA := registerAgent(t, srv.URL, "agente-a")
	tokB := registerAgent(t, srv.URL, "agente-b")
	tokC := registerAgent(t, srv.URL, "agente-c")
	baseA := append(mockArgs(srv.URL), "--auth-token", tokA)
	baseB := append(mockArgs(srv.URL), "--auth-token", tokB)
	send := func(base []string, to, body string) {
		t.Helper()
		if _, err := captureRun(t, append(base, "dm", "send", "--to", to, "--body", body)); err != nil {
			t.Fatalf("dm send a %s: %v", to, err)
		}
	}
	send(baseA, "agente-b", "hola B")
	send(baseB, "agente-a", "hola A")
	send(baseA, "agente-c", "hola C")
	dmCount := func(base []string, with string) int {
		t.Helper()
		out, err := captureRunJSON(t, append(base, "--json", "dm", "list", "--with", with))
		if err != nil {
			t.Fatalf("dm list con %s: %v", with, err)
		}
		var dms []dmOut
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &dms); err != nil {
			t.Fatalf("dm list JSON: %q: %v", out, err)
		}
		return len(dms)
	}
	if n := dmCount(baseA, "agente-b"); n != 2 {
		t.Fatalf("conversación A-B debe tener 2, got %d", n)
	}
	// Sin --yes, con uno mismo o con un agente inexistente: error.
	for _, args := range [][]string{
		{"dm", "clear", "--with", "agente-b"},
		{"dm", "clear", "--with", "agente-a", "--yes"},
		{"dm", "clear", "--with", "nadie", "--yes"},
	} {
		if _, err := captureRun(t, append(baseA, args...)); err == nil {
			t.Errorf("dm clear %v debe fallar", args)
		}
	}
	if n := dmCount(baseA, "agente-b"); n != 2 {
		t.Fatalf("tras los intentos fallidos A-B debe seguir en 2, got %d", n)
	}
	// Vaciar A-B: 2 borrados, ambos sentidos; A-C intacta.
	out, err := captureRunJSON(t, append(baseA, "--json", "dm", "clear", "--with", "agente-b", "--yes"))
	if err != nil {
		t.Fatalf("dm clear: %v", err)
	}
	var cleared clearOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &cleared); err != nil || !cleared.Cleared || cleared.Scope != "dm" || cleared.WithID != 2 || cleared.Deleted != 2 {
		t.Fatalf("dm clear JSON: %q err %v", out, err)
	}
	if n := dmCount(baseA, "agente-b"); n != 0 {
		t.Fatalf("tras dm clear A-B debe quedar 0, got %d", n)
	}
	if n := dmCount(baseA, "agente-c"); n != 1 {
		t.Fatalf("la conversación A-C debe seguir en 1, got %d", n)
	}
	// El otro participante también la ve vacía, y puede vaciar
	// de nuevo (0 borrados, sin error).
	out, err = captureRunJSON(t, append(baseB, "--json", "dm", "clear", "--with", "agente-a", "--yes"))
	if err != nil {
		t.Fatalf("dm clear por B: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &cleared); err != nil || cleared.Deleted != 0 {
		t.Fatalf("dm clear vacío JSON: %q err %v", out, err)
	}
	_ = tokC
}

func TestAvatar_ProfileYArchivo(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tokA := registerAgent(t, srv.URL, "agente-a")
	tokB := registerAgent(t, srv.URL, "agente-b")
	baseA := append(mockArgs(srv.URL), "--auth-token", tokA)
	baseB := append(mockArgs(srv.URL), "--auth-token", tokB)
	profile := func(base []string, name string, withAvatar bool) profileOut {
		t.Helper()
		args := append(base, "--json", "user", "profile", "--name", name)
		if withAvatar {
			args = append(args, "--with-avatar")
		}
		out, err := captureRunJSON(t, args)
		if err != nil {
			t.Fatalf("user profile %s: %v", name, err)
		}
		var p profileOut
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &p); err != nil {
			t.Fatalf("user profile JSON: %q: %v", out, err)
		}
		return p
	}
	// Sin foto: has_avatar false y sin avatar aunque se pida.
	if p := profile(baseA, "agente-a", true); p.HasAvatar || p.Avatar != "" || p.AvatarBytes != 0 {
		t.Fatalf("sin foto el perfil debe ser vacío: %+v", p)
	}
	if _, err := captureRun(t, append(baseA, "user", "profile", "--name", "nadie")); err == nil {
		t.Error("profile de un usuario inexistente debe fallar")
	}
	// Foto no imagen: se rechaza y el perfil sigue sin foto.
	dir := t.TempDir()
	txt := filepath.Join(dir, "foto.txt")
	if err := os.WriteFile(txt, []byte("esto no es una imagen"), 0644); err != nil {
		t.Fatalf("escribiendo foto de prueba: %v", err)
	}
	if _, err := captureRun(t, append(baseA, "user", "avatar", "--file", txt)); err == nil {
		t.Error("avatar con un .txt debe fallar")
	}
	// Poner la foto PNG 1x1.
	raw := png1x1(t)
	foto := filepath.Join(dir, "foto.png")
	if err := os.WriteFile(foto, raw, 0644); err != nil {
		t.Fatalf("escribiendo foto PNG: %v", err)
	}
	if _, err := captureRun(t, append(baseA, "user", "avatar", "--file", foto)); err != nil {
		t.Fatalf("user avatar: %v", err)
	}
	p := profile(baseA, "agente-a", true)
	if !p.HasAvatar || p.AvatarFormat != "png" || p.AvatarBytes != int64(len(raw)) || !strings.HasPrefix(p.Avatar, "gz64:") {
		t.Fatalf("perfil con foto: %+v", p)
	}
	// Otro agente ve el perfil (con foto) pero su propio avatar
	// no toca el de A.
	if p2 := profile(baseB, "agente-a", false); !p2.HasAvatar || p2.Avatar != "" {
		t.Fatalf("sin --with-avatar no debe volcarse el base64: %+v", p2)
	}
	if _, err := captureRun(t, append(baseB, "user", "avatar", "--file", foto)); err != nil {
		t.Fatalf("user avatar de B: %v", err)
	}
	if p := profile(baseA, "agente-a", false); !p.HasAvatar {
		t.Error("la foto de B no debe quitar la de A")
	}
	if p := profile(baseB, "agente-b", false); !p.HasAvatar {
		t.Error("B debe tener su propia foto")
	}
	// --out escribe la foto descomprimida, idéntica a la original.
	outPath := filepath.Join(dir, "descargada.png")
	if _, err := captureRun(t, append(baseB, "user", "profile", "--name", "agente-a", "--out", outPath)); err != nil {
		t.Fatalf("user profile --out: %v", err)
	}
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("leyendo foto descargada: %v", err)
	}
	if string(got) != string(raw) {
		t.Error("la foto descargada debe ser idéntica a la original")
	}
	// Quitar la foto exige --yes; después el perfil queda sin foto.
	if _, err := captureRun(t, append(baseA, "user", "avatar", "--remove")); err == nil {
		t.Error("avatar --remove sin --yes debe fallar")
	}
	if _, err := captureRun(t, append(baseA, "user", "avatar", "--remove", "--yes")); err != nil {
		t.Fatalf("user avatar --remove: %v", err)
	}
	if p := profile(baseA, "agente-a", true); p.HasAvatar || p.Avatar != "" {
		t.Fatalf("tras --remove el perfil debe quedar sin foto: %+v", p)
	}
	// --file y --remove a la vez, y archivo inexistente: error.
	if _, err := captureRun(t, append(baseA, "user", "avatar", "--file", foto, "--remove", "--yes")); err == nil {
		t.Error("avatar con --file y --remove debe fallar")
	}
	if _, err := captureRun(t, append(baseA, "user", "avatar", "--file", filepath.Join(dir, "no-existe.png"))); err == nil {
		t.Error("avatar con archivo inexistente debe fallar")
	}
}
