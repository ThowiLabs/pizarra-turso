// Tests de la tarea 04: compartir archivos, fallback, ayuda, skill.

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// errTestFallo es el error genérico de los providers de prueba.
var errTestFallo = errors.New("fallo de prueba")

func TestShare_ZipCifrarDescifrarDescomprimir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hola mundo"), 0644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "b.txt"), []byte("segundo"), 0644); err != nil {
		t.Fatal(err)
	}
	// Archivo suelto.
	zipData, base, err := zipInput(filepath.Join(dir, "a.txt"))
	if err != nil || base != "a.txt" {
		t.Fatalf("zipInput archivo: %v %q", err, base)
	}
	// Carpeta.
	zipDir, base, err := zipInput(dir)
	if err != nil || base != filepath.Base(dir) {
		t.Fatalf("zipInput carpeta: %v %q", err, base)
	}
	// Roundtrip con cifrado.
	pass, err := GenerateSharePassword()
	if err != nil || len(pass) != 32 {
		t.Fatalf("GenerateSharePassword: %q %v", pass, err)
	}
	blob, err := encryptBlob(pass, zipDir)
	if err != nil {
		t.Fatalf("encryptBlob: %v", err)
	}
	if !isEncryptedBlob(blob) || strings.Contains(string(blob), "hola mundo") {
		t.Error("el blob cifrado debe llevar magic PZS1 y no contener el claro")
	}
	plain, err := decryptBlob(pass, blob)
	if err != nil {
		t.Fatalf("decryptBlob: %v", err)
	}
	if string(plain) != string(zipDir) {
		t.Error("el descifrado no devuelve el zip original")
	}
	if _, err := decryptBlob("contraseña-incorrecta-000000000000", blob); err == nil {
		t.Error("descifrar con otra contraseña debe fallar")
	}
	if _, err := decryptBlob(pass, zipData); err == nil {
		t.Error("descifrar un blob sin magic debe fallar")
	}
	// Descomprimir: los dos archivos con su contenido.
	out := t.TempDir()
	n, err := unzipBytes(plain, out)
	if err != nil || n != 2 {
		t.Fatalf("unzipBytes: n=%d err=%v", n, err)
	}
	b, err := os.ReadFile(filepath.Join(out, "a.txt"))
	if err != nil || string(b) != "hola mundo" {
		t.Errorf("a.txt tras unzip: %q %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(out, "sub", "b.txt"))
	if err != nil || string(b) != "segundo" {
		t.Errorf("sub/b.txt tras unzip: %q %v", b, err)
	}
	// Zip-slip: una entrada con .. no debe escribir fuera.
	if _, err := unzipBytes(zipSlipBytes(t), out); err == nil {
		t.Error("unzipBytes debe rechazar entradas con ..")
	}
}

// zipSlipBytes construye un zip con una entrada "../escape.txt".
func zipSlipBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestShare_GenerarCodigoYPassword(t *testing.T) {
	code, err := GenerateShareCode()
	if err != nil || len(code) != 8 {
		t.Fatalf("GenerateShareCode: %q %v", code, err)
	}
	for _, r := range code {
		if !strings.ContainsRune(shareAlphabet, r) {
			t.Fatalf("código con carácter fuera del alfabeto: %q", code)
		}
	}
	a, _ := GenerateShareCode()
	b, _ := GenerateShareCode()
	if a == b {
		t.Error("dos códigos no deben repetirse")
	}
}

func TestShare_FallbackPrimeroFallaSegundoOK(t *testing.T) {
	fail := providerDef{
		name:   "falla-siempre",
		expiry: "nunca",
		upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
			return "", "", errTestFallo
		},
	}
	ok := providerDef{
		name:   "funciona",
		expiry: "siempre",
		upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
			return "https://ejemplo.test/archivo", "id-1", nil
		},
	}
	p, u, fileID, attempted, err := uploadWithFallback(context.Background(), []providerDef{fail, ok}, "a.zip.pzs1", []byte("datos"))
	if err != nil {
		t.Fatalf("uploadWithFallback: %v", err)
	}
	if p.name != "funciona" || u != "https://ejemplo.test/archivo" || fileID != "id-1" {
		t.Errorf("provider elegido inesperado: %+v %q %q", p, u, fileID)
	}
	if len(attempted) != 1 || attempted[0].Provider != "falla-siempre" {
		t.Errorf("attempted debe registrar el fallo: %+v", attempted)
	}
	// Todos fallan: error con el último y la lista completa.
	_, _, _, attempted, err = uploadWithFallback(context.Background(), []providerDef{fail, fail}, "a.zip.pzs1", []byte("datos"))
	if err == nil || len(attempted) != 2 {
		t.Errorf("todos fallan debe dar error con 2 intentos: err=%v attempted=%+v", err, attempted)
	}
}

func TestShare_ParseDlLink(t *testing.T) {
	html := `<html><a href="/dl/abc123/456/archivo.zip.pzs1">Descargar</a></html>`
	got, err := parseDlLink("https://tmpfiles.org/123/archivo.zip.pzs1", html)
	if err != nil || got != "https://tmpfiles.org/dl/abc123/456/archivo.zip.pzs1" {
		t.Errorf("parseDlLink relativo: %q %v", got, err)
	}
	html2 := `<a href="https://onlyfiles.com/dl/tok/789/f.zip">x</a>`
	got, err = parseDlLink("https://onlyfiles.com/789/f.zip", html2)
	if err != nil || got != "https://onlyfiles.com/dl/tok/789/f.zip" {
		t.Errorf("parseDlLink absoluto: %q %v", got, err)
	}
	if _, err := parseDlLink("https://tmpfiles.org/1/f", "<html>sin enlace</html>"); err == nil {
		t.Error("sin enlace /dl/ debe fallar")
	}
}

func TestShare_DescargaTempShPorPOST(t *testing.T) {
	want := []byte("contenido-del-archivo")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(want)
			return
		}
		// GET devuelve la página HTML (como temp.sh real).
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>pagina de descarga</html>"))
	}))
	defer srv.Close()
	got, err := downloadPost(context.Background(), srv.URL+"/abc/archivo.zip.pzs1")
	if err != nil || string(got) != string(want) {
		t.Errorf("downloadPost: %q %v", got, err)
	}
	if _, err := downloadGet(context.Background(), srv.URL+"/abc/archivo.zip.pzs1"); err == nil {
		t.Error("downloadGet debe rechazar una respuesta HTML")
	}
}

func TestShare_AyudaContieneTodosLosComandos(t *testing.T) {
	out, err := captureRun(t, []string{"--help"})
	if err != nil {
		t.Fatalf("--help: %v", err)
	}
	for _, cmd := range []string{"register", "login", "user", "board", "note", "chat", "dm", "secret", "share", "skill", "prompt", "help"} {
		if !strings.Contains(out, cmd) {
			t.Errorf("la ayuda no menciona %q", cmd)
		}
	}
	// Sin argumentos y con "help" también imprimen la ayuda.
	for _, args := range [][]string{{}, {"help"}, {"-h"}} {
		out, err := captureRun(t, args)
		if err != nil {
			t.Fatalf("ayuda %v: %v", args, err)
		}
		if !strings.Contains(out, "share") || !strings.Contains(out, "skill") {
			t.Errorf("ayuda %v incompleta: %q", args, out)
		}
	}
	// Ayuda por subcomando.
	for _, args := range [][]string{
		{"share", "--help"}, {"share", "upload", "--help"}, {"share", "download", "--help"},
		{"skill", "--help"}, {"board", "--help"}, {"secret", "--help"},
	} {
		out, err := captureRun(t, args)
		if err != nil {
			t.Fatalf("ayuda %v: %v", args, err)
		}
		if !strings.Contains(out, "Uso:") {
			t.Errorf("ayuda %v sin Uso: %q", args, out)
		}
	}
}

func TestSkill_SinSecretos(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skill-pizarra.md")
	out, err := captureRun(t, []string{"skill", "--out", path})
	if err != nil {
		t.Fatalf("skill --out: %v", err)
	}
	if !strings.Contains(out, "skill escrito") {
		t.Errorf("skill --out debe confirmar: %q", out)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if strings.Contains(text, "eyJ") {
		t.Error("el skill no debe contener tokens (eyJ)")
	}
	if strings.Contains(text, "turso.io") && !strings.Contains(text, "TU-BASE.turso.io") {
		t.Error("el skill no debe contener un host Turso real")
	}
	if !strings.Contains(text, "libsql://TU-BASE.turso.io") || !strings.Contains(text, "TU-TOKEN") || !strings.Contains(text, "agente-ejemplo") {
		t.Error("el skill debe usar placeholders TU-BASE, TU-TOKEN y agente-ejemplo")
	}
	for _, cmd := range []string{"share upload", "share download", "--json", "--auth-token", "0600"} {
		if !strings.Contains(text, cmd) {
			t.Errorf("el skill no menciona %q", cmd)
		}
	}
	// Sin --out, a stdout.
	out, err = captureRun(t, []string{"skill"})
	if err != nil {
		t.Fatalf("skill a stdout: %v", err)
	}
	if !strings.Contains(out, "skill-pizarra") {
		t.Errorf("skill a stdout incompleto: %q", out)
	}
}

func TestTelegram_SinConfigNoNotifica(t *testing.T) {
	resetLDFlags(t)
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_CHAT_ID", "")
	oldTok, oldChat := telegramBotToken, telegramChatID
	telegramBotToken, telegramChatID = "", ""
	t.Cleanup(func() { telegramBotToken, telegramChatID = oldTok, oldChat })
	if err := notifyTelegram("", "", "hola"); err != nil {
		t.Errorf("sin token/chat no debe notificar ni fallar: %v", err)
	}
	tok, chat := resolveTelegram("", "")
	if tok != "" || chat != "" {
		t.Errorf("sin config debe resolver vacío: %q %q", tok, chat)
	}
	// Precedencia: flag > env > ldflags.
	t.Setenv("TELEGRAM_BOT_TOKEN", "token-env")
	t.Setenv("TELEGRAM_CHAT_ID", "chat-env")
	telegramBotToken, telegramChatID = "token-ldflags", "chat-ldflags"
	tok, chat = resolveTelegram("token-flag", "chat-flag")
	if tok != "token-flag" || chat != "chat-flag" {
		t.Errorf("flag debe ganar: %q %q", tok, chat)
	}
	tok, chat = resolveTelegram("", "")
	if tok != "token-env" || chat != "chat-env" {
		t.Errorf("env debe ganar a ldflags: %q %q", tok, chat)
	}
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_CHAT_ID", "")
	tok, chat = resolveTelegram("", "")
	if tok != "token-ldflags" || chat != "chat-ldflags" {
		t.Errorf("ldflags debe usarse: %q %q", tok, chat)
	}
	// Con token inválido, la notificación falla (best-effort: el
	// llamador lo convierte en warning, no en error del comando).
	if err := notifyTelegram("token-falso", "123", "hola"); err == nil {
		t.Error("notificar con token falso debe fallar")
	}
}

// fakeProvider es un provider de pruebas: guarda el blob en
// memoria y lo devuelve al descargar. Se instala con
// providerChainOverride.
type fakeProvider struct {
	data []byte
}

func (f *fakeProvider) def() providerDef {
	return providerDef{
		name:   "fake",
		expiry: "prueba",
		upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
			f.data = append([]byte(nil), data...)
			return "https://fake.test/" + filename, "fake-1", nil
		},
		download: func(ctx context.Context, u, _ string) ([]byte, error) {
			if f.data == nil {
				return nil, errTestFallo
			}
			return append([]byte(nil), f.data...), nil
		},
	}
}

func TestShare_UploadDownloadConTursoMock(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	fake := &fakeProvider{}
	old := providerChainOverride
	providerChainOverride = []providerDef{fake.def()}
	t.Cleanup(func() { providerChainOverride = old })

	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "nota.txt"), []byte("contenido de prueba"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := captureRunJSON(t, append(mockArgs(srv.URL), "--json", "share", "upload", "--provider", "fake", filepath.Join(src, "nota.txt")))
	if err != nil {
		t.Fatalf("share upload: %v (stdout %q)", err, out)
	}
	var up shareUploadOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &up); err != nil {
		t.Fatalf("share upload JSON: %v", err)
	}
	if up.Code == "" || len(up.Code) != 8 || up.Provider != "fake" || up.Password == "" || len(up.Password) != 32 || !up.Stored {
		t.Fatalf("share upload incompleto: %+v", up)
	}
	if !strings.HasPrefix(up.FileName, "nota.txt.zip.pzs1") {
		t.Errorf("nombre subido inesperado: %q", up.FileName)
	}
	// list e info lo encuentran.
	out, err = captureRunJSON(t, append(mockArgs(srv.URL), "--json", "share", "list"))
	if err != nil {
		t.Fatalf("share list: %v", err)
	}
	var list []shareOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &list); err != nil || len(list) != 1 || list[0].Code != up.Code {
		t.Fatalf("share list: %q err %v", out, err)
	}
	out, err = captureRunJSON(t, append(mockArgs(srv.URL), "--json", "share", "info", "--id", up.Code))
	if err != nil {
		t.Fatalf("share info: %v", err)
	}
	var info shareOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &info); err != nil || info.SHA256 == "" {
		t.Fatalf("share info: %q err %v", out, err)
	}
	// Descargar por código: el archivo vuelve con su contenido.
	dst := t.TempDir()
	out, err = captureRunJSON(t, append(mockArgs(srv.URL), "--json", "share", "download", "--id", up.Code, "--out", dst))
	if err != nil {
		t.Fatalf("share download: %v (stdout %q)", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dst, "nota.txt"))
	if err != nil || string(b) != "contenido de prueba" {
		t.Errorf("archivo descargado: %q %v", b, err)
	}
	// Con el blob corrupto, el sha256 no coincide y no se escribe.
	fake.data = append([]byte(nil), fake.data...)
	fake.data[10] ^= 0xFF
	dst2 := t.TempDir()
	if _, err := captureRun(t, append(mockArgs(srv.URL), "share", "download", "--id", up.Code, "--out", dst2)); err == nil {
		t.Error("blob corrupto debe fallar por sha256")
	} else if !strings.Contains(err.Error(), "sha256") {
		t.Errorf("error esperado de sha256, got %v", err)
	}
	entries, _ := os.ReadDir(dst2)
	if len(entries) != 0 {
		t.Error("con sha256 inválido no debe escribirse nada")
	}
	// Borrar el registro.
	if _, err := captureRun(t, append(mockArgs(srv.URL), "share", "delete", "--id", up.Code, "--yes")); err != nil {
		t.Fatalf("share delete: %v", err)
	}
	if _, err := captureRun(t, append(mockArgs(srv.URL), "share", "info", "--id", up.Code)); err == nil {
		t.Error("tras delete, info debe fallar")
	}
}

func TestShare_UploadStandaloneSinTurso(t *testing.T) {
	resetLDFlags(t)
	t.Setenv("TURSO_DATABASE_URL", "")
	t.Setenv("TURSO_AUTH_TOKEN", "")
	fake := &fakeProvider{}
	old := providerChainOverride
	providerChainOverride = []providerDef{fake.def()}
	t.Cleanup(func() { providerChainOverride = old })
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "f.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := captureRunJSON(t, []string{"--json", "share", "upload", "--provider", "fake", filepath.Join(src, "f.txt")})
	if err != nil {
		t.Fatalf("share upload standalone: %v (stdout %q)", err, out)
	}
	var up shareUploadOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &up); err != nil {
		t.Fatalf("share upload standalone JSON: %v", err)
	}
	if up.Stored {
		t.Error("sin Turso, el registro no debe guardarse")
	}
	if !strings.Contains(up.Note, "sin Turso") {
		t.Errorf("standalone debe avisar que no se guardó: %+v", up)
	}
}

func TestShare_GofileSinDescargaCLI(t *testing.T) {
	p := gofileProvider()
	if !p.humanOnly {
		t.Error("gofile debe marcarse como solo-para-humano")
	}
	if _, err := p.download(context.Background(), "https://gofile.io/d/abc123", ""); err == nil {
		t.Error("la descarga de gofile por CLI debe fallar siempre")
	} else if !strings.Contains(err.Error(), "navegador") {
		t.Errorf("error de gofile debe mencionar el navegador: %v", err)
	}
}
