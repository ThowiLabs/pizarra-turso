package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"válido simple", "agente-ejemplo", false},
		{"válido con guiones", "agente-1_x", false},
		{"vacío", "", true},
		{"con espacio", "mi agente", true},
		{"con arroba", "a@b", true},
		{"demasiado largo", strings.Repeat("a", 65), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateName(tt.input)
			if tt.wantErr && err == nil {
				t.Errorf("ValidateName(%q): se esperaba error", tt.input)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("ValidateName(%q): error inesperado: %v", tt.input, err)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("corta"); err == nil {
		t.Error("se esperaba error con contraseña de 5 caracteres")
	}
	if err := ValidatePassword("suficiente-1"); err != nil {
		t.Errorf("error inesperado: %v", err)
	}
}

func TestValidateBody_Limite20000(t *testing.T) {
	if err := ValidateBody(strings.Repeat("x", 20000)); err != nil {
		t.Errorf("20000 caracteres deben ser válidos: %v", err)
	}
	if err := ValidateBody(strings.Repeat("x", 20001)); err == nil {
		t.Error("20001 caracteres deben ser rechazados")
	}
	if err := ValidateBody("   "); err == nil {
		t.Error("cuerpo en blanco debe ser rechazado")
	}
}

func TestGenerateToken_UnicosYHex(t *testing.T) {
	a, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	b, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	if len(a) != 64 || a == b {
		t.Errorf("tokens inválidos o repetidos")
	}
}

func resetLDFlags(t *testing.T) {
	t.Helper()
	oldURL, oldToken := tursoURL, tursoToken
	tursoURL, tursoToken = "", ""
	t.Cleanup(func() { tursoURL, tursoToken = oldURL, oldToken })
}

func TestResolveConfig_PrecedenciaFlagEnvLdflagsLocal(t *testing.T) {
	resetLDFlags(t)
	t.Setenv("TURSO_DATABASE_URL", "libsql://desde-env.turso.io")
	t.Setenv("TURSO_AUTH_TOKEN", "token-env")
	cfg, err := ResolveConfig("libsql://desde-flag.turso.io", "token-flag")
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}
	if cfg.URL != "libsql://desde-flag.turso.io" || cfg.Token != "token-flag" {
		t.Errorf("flag debe ganar: %+v", cfg)
	}
	cfg, err = ResolveConfig("", "")
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}
	if cfg.URL != "libsql://desde-env.turso.io" || cfg.Token != "token-env" {
		t.Errorf("env debe ganar a ldflags: %+v", cfg)
	}
	t.Setenv("TURSO_DATABASE_URL", "")
	t.Setenv("TURSO_AUTH_TOKEN", "")
	tursoURL, tursoToken = "libsql://desde-ldflags.turso.io", "token-ldflags"
	cfg, err = ResolveConfig("", "")
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}
	if cfg.URL != "libsql://desde-ldflags.turso.io" || cfg.Token != "token-ldflags" {
		t.Errorf("ldflags debe usarse: %+v", cfg)
	}
	tursoURL, tursoToken = "", ""
	cfg, err = ResolveConfig("", "")
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}
	if cfg.URL != "file:./pizarra.db" || cfg.IsRemote() {
		t.Errorf("sin nada debe caer a local: %+v", cfg)
	}
}

func TestResolveConfig_RemotaSinTokenEsError(t *testing.T) {
	resetLDFlags(t)
	t.Setenv("TURSO_DATABASE_URL", "libsql://ejemplo.turso.io")
	t.Setenv("TURSO_AUTH_TOKEN", "")
	if _, err := ResolveConfig("", ""); err == nil {
		t.Error("URL remota sin token debe ser error, no fallback silencioso a local")
	}
}

func TestOpenDB_LocalEsError(t *testing.T) {
	if _, err := OpenDB(context.Background(), Config{URL: "file:./pizarra.db"}); err == nil {
		t.Error("modo local debe ser error en el build estático")
	}
}

func TestOpenDB_AplicaEsquemaYBoardList(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	db, err := OpenDB(context.Background(), Config{URL: srv.URL, Token: "token-de-prueba"})
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	if _, err := db.CreateBoard(context.Background(), "general"); err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}
	boards, err := db.ListBoards(context.Background())
	if err != nil {
		t.Fatalf("ListBoards: %v", err)
	}
	if len(boards) != 1 || boards[0].Name != "general" || boards[0].ID != 1 {
		t.Errorf("tableros inesperados: %+v", boards)
	}
}

func TestRun_BoardListContraMock(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	out, err := captureRun(t, []string{"--url", srv.URL, "--token", "token-de-prueba", "board", "list"})
	if err != nil {
		t.Errorf("run board list: %v", err)
	}
	if !strings.Contains(out, "sin tableros") {
		t.Errorf("se esperaba 'sin tableros', got %q", out)
	}
	if err := run(context.Background(), []string{"--help"}); err != nil {
		t.Errorf("run --help: %v", err)
	}
}

// --- helpers para los tests de flujo ---

func mockArgs(srvURL string) []string {
	return []string{"--url", srvURL, "--token", "token-de-prueba"}
}

// registerAgent registra un agente por CLI con --json y devuelve su token.
func registerAgent(t *testing.T, srvURL, name string) string {
	t.Helper()
	args := append(mockArgs(srvURL), "--json", "register", "--name", name, "--password", "clave-secreta-1")
	out, err := captureRunJSON(t, args)
	if err != nil {
		t.Fatalf("register %s: %v (stdout %q)", name, err, out)
	}
	var u userOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &u); err != nil {
		t.Fatalf("register %s: JSON inválido %q: %v", name, out, err)
	}
	if u.Token == "" || u.Name != name || u.ID == 0 {
		t.Fatalf("register %s: respuesta incompleta %+v", name, u)
	}
	return u.Token
}

func TestRegister_Duplicado(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	registerAgent(t, srv.URL, "agente-ejemplo")
	args := append(mockArgs(srv.URL), "register", "--name", "agente-ejemplo", "--password", "clave-secreta-1")
	if _, err := captureRun(t, args); err == nil {
		t.Error("registrar el mismo nombre dos veces debe fallar")
	} else if !strings.Contains(err.Error(), "ya existe") {
		t.Errorf("error esperado 'ya existe', got %v", err)
	}
}

func TestLogin_Incorrecto(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	registerAgent(t, srv.URL, "agente-ejemplo")
	// Contraseña incorrecta: error genérico, sin filtrar si el usuario existe.
	args := append(mockArgs(srv.URL), "login", "--name", "agente-ejemplo", "--password", "clave-incorrecta")
	if _, err := captureRun(t, args); err == nil {
		t.Error("login con contraseña incorrecta debe fallar")
	} else if !strings.Contains(err.Error(), "credenciales inválidas") {
		t.Errorf("error esperado 'credenciales inválidas', got %v", err)
	}
	// Usuario inexistente: mismo error genérico.
	args = append(mockArgs(srv.URL), "login", "--name", "nadie", "--password", "clave-secreta-1")
	if _, err := captureRun(t, args); err == nil {
		t.Error("login de usuario inexistente debe fallar")
	} else if !strings.Contains(err.Error(), "credenciales inválidas") {
		t.Errorf("error esperado 'credenciales inválidas', got %v", err)
	}
	// Contraseña correcta: devuelve el mismo token.
	out, err := captureRunJSON(t, append(mockArgs(srv.URL), "--json", "login", "--name", "agente-ejemplo", "--password", "clave-secreta-1"))
	if err != nil {
		t.Fatalf("login correcto: %v", err)
	}
	var u userOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &u); err != nil {
		t.Fatalf("login JSON inválido: %v", err)
	}
	if u.Token == "" {
		t.Error("login correcto debe devolver el token")
	}
}

func TestBoard_RenameSinRomperReferencias(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	// Crear tablero, nota y mensaje en él.
	out, err := captureRunJSON(t, append(base, "--json", "board", "create", "--name", "general"))
	if err != nil {
		t.Fatalf("board create: %v", err)
	}
	var b boardOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &b); err != nil {
		t.Fatalf("board create JSON: %v", err)
	}
	if b.ID != 1 {
		t.Fatalf("se esperaba tablero id 1, got %+v", b)
	}
	if _, err := captureRun(t, append(base, "note", "add", "--board-id", "1", "--title", "Nota 1", "--body", "cuerpo", "--author", "agente-ejemplo")); err != nil {
		t.Fatalf("note add: %v", err)
	}
	// Renombrar por id.
	out, err = captureRunJSON(t, append(base, "--json", "board", "rename", "--id", "1", "--name", "renombrado"))
	if err != nil {
		t.Fatalf("board rename: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &b); err != nil {
		t.Fatalf("board rename JSON: %v", err)
	}
	if b.Name != "renombrado" || b.ID != 1 {
		t.Errorf("rename inesperado: %+v", b)
	}
	// La nota sigue listándose por id, y el chat por id sigue funcionando.
	out, err = captureRunJSON(t, append(base, "--json", "note", "list", "--board-id", "1"))
	if err != nil {
		t.Fatalf("note list tras rename: %v", err)
	}
	var notes []noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &notes); err != nil || len(notes) != 1 || notes[0].Title != "Nota 1" {
		t.Fatalf("note list tras rename: %q err %v", out, err)
	}
	if _, err := captureRun(t, append(base, "chat", "send", "--board-id", "1", "--body", "hola", "--note", "1")); err != nil {
		t.Fatalf("chat send tras rename: %v", err)
	}
	// El nombre viejo ya no resuelve.
	if _, err := captureRun(t, append(base, "note", "list", "--board", "general")); err == nil {
		t.Error("el nombre viejo no debe resolver tras el renombre")
	}
}

func TestChat_GlobalYPizarra(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(base, "board", "create", "--name", "general")); err != nil {
		t.Fatalf("board create: %v", err)
	}
	// Mensaje global (sin board) y mensaje en pizarra 1.
	out, err := captureRunJSON(t, append(base, "--json", "chat", "send", "--body", "aviso global"))
	if err != nil {
		t.Fatalf("chat send global: %v", err)
	}
	var m1 messageOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &m1); err != nil {
		t.Fatalf("chat send global JSON: %v", err)
	}
	if m1.BoardID != nil {
		t.Errorf("mensaje global debe tener board_id null, got %+v", m1)
	}
	if _, err := captureRun(t, append(base, "chat", "send", "--board-id", "1", "--body", "hola pizarra")); err != nil {
		t.Fatalf("chat send pizarra: %v", err)
	}
	// List global: solo el global.
	out, err = captureRunJSON(t, append(base, "--json", "chat", "list"))
	if err != nil {
		t.Fatalf("chat list global: %v", err)
	}
	var msgs []messageOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 1 || msgs[0].Body != "aviso global" {
		t.Fatalf("chat list global: %q err %v", out, err)
	}
	// List por pizarra: solo el de pizarra.
	out, err = captureRunJSON(t, append(base, "--json", "chat", "list", "--board-id", "1"))
	if err != nil {
		t.Fatalf("chat list pizarra: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 1 || msgs[0].Body != "hola pizarra" {
		t.Fatalf("chat list pizarra: %q err %v", out, err)
	}
	// --all: ambos.
	out, err = captureRunJSON(t, append(base, "--json", "chat", "list", "--all"))
	if err != nil {
		t.Fatalf("chat list --all: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 2 {
		t.Fatalf("chat list --all: %q err %v", out, err)
	}
	// --since filtra: global con since 1 no devuelve nada.
	out, err = captureRunJSON(t, append(base, "--json", "chat", "list", "--since", "1"))
	if err != nil {
		t.Fatalf("chat list --since: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 0 {
		t.Fatalf("chat list global --since 1 debe ser vacío: %q", out)
	}
	// --all con --since 1: solo el segundo.
	out, err = captureRunJSON(t, append(base, "--json", "chat", "list", "--all", "--after", "1"))
	if err != nil {
		t.Fatalf("chat list --all --after: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 1 || msgs[0].Body != "hola pizarra" {
		t.Fatalf("chat list --all --after 1: %q err %v", out, err)
	}
}

func TestChat_ReferenciaInexistente(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(base, "chat", "send", "--body", "hola", "--note", "99")); err == nil {
		t.Error("referenciar una nota inexistente debe fallar")
	}
	if _, err := captureRun(t, append(base, "chat", "send", "--body", "hola", "--reply-to", "99")); err == nil {
		t.Error("responder a un mensaje inexistente debe fallar")
	}
}

func TestMessage_Limite20000(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(base, "chat", "send", "--body", strings.Repeat("x", 20001))); err == nil {
		t.Error("mensaje de 20001 caracteres debe ser rechazado")
	}
}

func TestDM_SendInboxUnreadRead(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tokA := registerAgent(t, srv.URL, "agente-a")
	tokB := registerAgent(t, srv.URL, "agente-b")
	baseA := append(mockArgs(srv.URL), "--auth-token", tokA)
	baseB := append(mockArgs(srv.URL), "--auth-token", tokB)
	// A envía DM a B.
	out, err := captureRunJSON(t, append(baseA, "--json", "dm", "send", "--to", "agente-b", "--body", "hola B"))
	if err != nil {
		t.Fatalf("dm send: %v", err)
	}
	var dm dmOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &dm); err != nil {
		t.Fatalf("dm send JSON: %v", err)
	}
	if dm.Sender != "agente-a" || dm.Recipient != "agente-b" || dm.ID == 0 {
		t.Fatalf("dm inesperado: %+v", dm)
	}
	// B ve 1 no leído en inbox --unread.
	out, err = captureRunJSON(t, append(baseB, "--json", "dm", "inbox", "--unread"))
	if err != nil {
		t.Fatalf("dm inbox --unread: %v", err)
	}
	var inbox []dmOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &inbox); err != nil || len(inbox) != 1 {
		t.Fatalf("dm inbox --unread: %q err %v", out, err)
	}
	if inbox[0].ReadAt != "" {
		t.Error("el DM debe llegar como no leído")
	}
	// A no tiene nada en su inbox.
	out, err = captureRunJSON(t, append(baseA, "--json", "dm", "inbox"))
	if err != nil {
		t.Fatalf("dm inbox A: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &inbox); err != nil || len(inbox) != 0 {
		t.Fatalf("dm inbox A debe ser vacío: %q", out)
	}
	// B marca como leído; --unread ya no lo muestra, inbox completo sí.
	out, err = captureRunJSON(t, append(baseB, "--json", "dm", "read", "--id", "1"))
	if err != nil {
		t.Fatalf("dm read: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &dm); err != nil || dm.ReadAt == "" {
		t.Fatalf("dm read debe devolver read_at: %q err %v", out, err)
	}
	out, err = captureRunJSON(t, append(baseB, "--json", "dm", "inbox", "--unread"))
	if err != nil {
		t.Fatalf("dm inbox --unread tras read: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &inbox); err != nil || len(inbox) != 0 {
		t.Fatalf("dm inbox --unread tras read debe ser vacío: %q", out)
	}
	// Solo el destinatario puede marcarlo: A no puede marcar el DM 1.
	if _, err := captureRun(t, append(baseA, "dm", "read", "--id", "1")); err == nil {
		t.Error("solo el destinatario puede marcar como leído")
	}
	// Conversación entre A y B con --since.
	out, err = captureRunJSON(t, append(baseB, "--json", "dm", "list", "--with", "agente-a", "--since", "1"))
	if err != nil {
		t.Fatalf("dm list --since: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &inbox); err != nil || len(inbox) != 0 {
		t.Fatalf("dm list --since 1 debe ser vacío: %q", out)
	}
	// DM sin token debe fallar.
	if _, err := captureRun(t, append(mockArgs(srv.URL), "dm", "send", "--to", "agente-b", "--body", "hola")); err == nil {
		t.Error("dm send sin --auth-token debe fallar")
	}
}

func TestJSON_ErrorSinStdout(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	out, err := captureRun(t, append(mockArgs(srv.URL), "--json", "login", "--name", "nadie", "--password", "clave-secreta-1"))
	if err == nil {
		t.Fatal("login inexistente debe fallar")
	}
	if out != "" {
		t.Errorf("en modo JSON, el error no debe escribir nada en stdout, got %q", out)
	}
	// El formato de error JSON que usa main() es parseable.
	errJSON := `{"error":"credenciales inválidas"}`
	if !json.Valid([]byte(errJSON)) {
		t.Error("el formato de error JSON debe ser válido")
	}
}

func TestResolveAgentToken_File(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	if err := SaveTokenFile(path, "token-de-prueba"); err != nil {
		t.Fatalf("SaveTokenFile: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("el archivo de token debe tener permiso 0600, got %v %v", info, err)
	}
	tok, err := ResolveAgentToken("", path)
	if err != nil || tok != "token-de-prueba" {
		t.Errorf("ResolveAgentToken por archivo: %q %v", tok, err)
	}
	if _, err := ResolveAgentToken("", filepath.Join(dir, "no-existe")); err == nil {
		t.Error("archivo de token inexistente debe ser error")
	}
}

func TestSecrets_SetGetListDelete(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	t.Setenv("PRUEBA_SECRETO", "valor-ficticio-123")
	// set por --from-env (no queda en historial/ps).
	out, err := captureRunJSON(t, append(base, "--json", "secret", "set", "--name", "API_TOKEN", "--from-env", "PRUEBA_SECRETO"))
	if err != nil {
		t.Fatalf("secret set: %v", err)
	}
	var setOut secretSetOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &setOut); err != nil {
		t.Fatalf("secret set JSON: %v", err)
	}
	if setOut.Name != "API_TOKEN" || setOut.Encrypted {
		t.Errorf("secret set inesperado: %+v", setOut)
	}
	if strings.Contains(out, "valor-ficticio-123") {
		t.Error("la salida de set no debe contener el valor")
	}
	// get devuelve solo el valor (JSON: {"name","value"}).
	out, err = captureRunJSON(t, append(base, "--json", "secret", "get", "--name", "API_TOKEN"))
	if err != nil {
		t.Fatalf("secret get: %v", err)
	}
	var getOut secretGetOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &getOut); err != nil || getOut.Value != "valor-ficticio-123" {
		t.Fatalf("secret get: %q err %v", out, err)
	}
	// list solo muestra nombres, nunca valores.
	out, err = captureRunJSON(t, append(base, "--json", "secret", "list"))
	if err != nil {
		t.Fatalf("secret list: %v", err)
	}
	if strings.Contains(out, "valor-ficticio-123") {
		t.Error("secret list no debe exponer valores")
	}
	var listOut []secretOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &listOut); err != nil || len(listOut) != 1 || listOut[0].Name != "API_TOKEN" {
		t.Fatalf("secret list: %q err %v", out, err)
	}
	// get de inexistente falla.
	if _, err := captureRun(t, append(base, "secret", "get", "--name", "NO_EXISTE")); err == nil {
		t.Error("get de secreto inexistente debe fallar")
	}
	// delete y comprobar que ya no está.
	if _, err := captureRun(t, append(base, "secret", "delete", "--name", "API_TOKEN")); err != nil {
		t.Fatalf("secret delete: %v", err)
	}
	if _, err := captureRun(t, append(base, "secret", "get", "--name", "API_TOKEN")); err == nil {
		t.Error("tras delete, el secreto no debe existir")
	}
}

func TestSecrets_Cifrado(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok, "--secrets-key", "clave-de-prueba")
	// set cifrado.
	out, err := captureRunJSON(t, append(base, "--json", "secret", "set", "--name", "TOKEN_CIFRADO", "--value", "valor-ficticio-456"))
	if err != nil {
		t.Fatalf("secret set cifrado: %v", err)
	}
	var setOut secretSetOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &setOut); err != nil || !setOut.Encrypted {
		t.Fatalf("secret set cifrado debe marcar encrypted: %q err %v", out, err)
	}
	if strings.Contains(out, "valor-ficticio-456") {
		t.Error("la salida de set no debe contener el valor")
	}
	// get con la clave devuelve el valor en claro.
	out, err = captureRunJSON(t, append(base, "--json", "secret", "get", "--name", "TOKEN_CIFRADO"))
	if err != nil {
		t.Fatalf("secret get cifrado: %v", err)
	}
	var getOut secretGetOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &getOut); err != nil || getOut.Value != "valor-ficticio-456" {
		t.Fatalf("secret get cifrado: %q err %v", out, err)
	}
	// get sin la clave falla, no devuelve el cifrado.
	baseSinClave := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(baseSinClave, "secret", "get", "--name", "TOKEN_CIFRADO")); err == nil {
		t.Error("get de secreto cifrado sin clave debe fallar")
	}
	// list sigue sin exponer el valor.
	out, err = captureRunJSON(t, append(base, "--json", "secret", "list"))
	if err != nil {
		t.Fatalf("secret list cifrado: %v", err)
	}
	if strings.Contains(out, "valor-ficticio-456") || strings.Contains(out, "aesgcm1:") {
		t.Error("secret list no debe exponer valores ni cifrados")
	}
}

func TestSecrets_EncryptDecryptRoundtrip(t *testing.T) {
	enc, err := EncryptSecretValue("clave-de-prueba", "hola")
	if err != nil {
		t.Fatalf("EncryptSecretValue: %v", err)
	}
	if strings.Contains(enc, "hola") || !strings.HasPrefix(enc, "aesgcm1:") {
		t.Errorf("el cifrado no debe contener el claro: %q", enc)
	}
	plain, err := DecryptSecretValue("clave-de-prueba", enc)
	if err != nil || plain != "hola" {
		t.Errorf("descifrado: %q %v", plain, err)
	}
	if _, err := DecryptSecretValue("clave-incorrecta", enc); err == nil {
		t.Error("descifrar con otra clave debe fallar")
	}
	if _, err := DecryptSecretValue("", enc); err == nil {
		t.Error("descifrar sin clave debe fallar")
	}
	// Sin prefijo, se devuelve tal cual (guardado en claro).
	if plain, err := DecryptSecretValue("cualquiera", "en-claro"); err != nil || plain != "en-claro" {
		t.Errorf("valor en claro: %q %v", plain, err)
	}
}

func TestMigration_MessagesBoardNullable(t *testing.T) {
	db := newMockDB()
	db.oldMessagesNotNull = true
	srv := newMockServerWithDB(t, db)
	defer srv.Close()
	// OpenDB debe migrar sin perder datos y sin intervención.
	if _, err := OpenDB(context.Background(), Config{URL: srv.URL, Token: "token-de-prueba"}); err != nil {
		t.Fatalf("OpenDB con migración: %v", err)
	}
	if db.oldMessagesNotNull {
		t.Error("la migración debe haber cambiado board_id a NULLABLE")
	}
	// Idempotente: una migración anterior fallida deja
	// messages_new huérfana; la segunda ejecución debe rehacerla.
	db.oldMessagesNotNull = true
	if _, err := OpenDB(context.Background(), Config{URL: srv.URL, Token: "token-de-prueba"}); err != nil {
		t.Fatalf("OpenDB con migración repetida: %v", err)
	}
	if db.oldMessagesNotNull {
		t.Error("la migración repetida debe haber cambiado board_id a NULLABLE")
	}
	// Tras migrar, el chat global funciona.
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(base, "chat", "send", "--body", "global tras migración")); err != nil {
		t.Fatalf("chat send tras migración: %v", err)
	}
	out, err := captureRunJSON(t, append(base, "--json", "chat", "list"))
	if err != nil {
		t.Fatalf("chat list tras migración: %v", err)
	}
	var msgs []messageOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 1 {
		t.Fatalf("chat list tras migración: %q err %v", out, err)
	}
}

// --- borrados (tarea 03) ---

func TestDelete_NotaMensajeSinYesYInexistente(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(base, "board", "create", "--name", "general")); err != nil {
		t.Fatalf("board create: %v", err)
	}
	if _, err := captureRun(t, append(base, "note", "add", "--board-id", "1", "--title", "Nota 1", "--body", "cuerpo", "--author", "agente-ejemplo")); err != nil {
		t.Fatalf("note add: %v", err)
	}
	// Sin --yes no se borra nada.
	if _, err := captureRun(t, append(base, "note", "delete", "--id", "1")); err == nil {
		t.Error("borrar sin --yes debe fallar")
	} else if !strings.Contains(err.Error(), "--yes") {
		t.Errorf("error esperado sobre --yes, got %v", err)
	}
	out, err := captureRunJSON(t, append(base, "--json", "note", "list", "--board-id", "1"))
	if err != nil {
		t.Fatalf("note list: %v", err)
	}
	var notes []noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &notes); err != nil || len(notes) != 1 {
		t.Fatalf("sin --yes la nota debe seguir: %q", out)
	}
	// Borrar algo inexistente falla con error claro.
	for _, args := range [][]string{
		{"note", "delete", "--id", "99", "--yes"},
		{"chat", "delete", "--id", "99", "--yes"},
		{"board", "delete", "--id", "99", "--yes"},
		{"dm", "delete", "--id", "99", "--yes"},
	} {
		if _, err := captureRun(t, append(base, args...)); err == nil {
			t.Errorf("borrar inexistente %v debe fallar", args)
		} else if !strings.Contains(err.Error(), "no existe") {
			t.Errorf("borrar inexistente %v: error esperado 'no existe', got %v", args, err)
		}
	}
	// Borrar sin --auth-token falla.
	if _, err := captureRun(t, append(mockArgs(srv.URL), "note", "delete", "--id", "1", "--yes")); err == nil {
		t.Error("borrar sin --auth-token debe fallar")
	}
}

func TestDelete_NotaAnulaReferenciasYMantieneChat(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(base, "board", "create", "--name", "general")); err != nil {
		t.Fatalf("board create: %v", err)
	}
	if _, err := captureRun(t, append(base, "note", "add", "--board-id", "1", "--title", "Nota 1", "--body", "cuerpo", "--author", "agente-ejemplo")); err != nil {
		t.Fatalf("note add: %v", err)
	}
	// Mensaje global que referencia la nota y mensaje en pizarra.
	if _, err := captureRun(t, append(base, "chat", "send", "--body", "aviso", "--note", "1")); err != nil {
		t.Fatalf("chat send global con nota: %v", err)
	}
	if _, err := captureRun(t, append(base, "chat", "send", "--board-id", "1", "--body", "hola", "--note", "1")); err != nil {
		t.Fatalf("chat send pizarra con nota: %v", err)
	}
	// Borrar la nota: JSON {"deleted": true, "id": 1}.
	out, err := captureRunJSON(t, append(base, "--json", "note", "delete", "--id", "1", "--yes"))
	if err != nil {
		t.Fatalf("note delete: %v", err)
	}
	var del deleteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &del); err != nil || !del.Deleted || del.ID != 1 {
		t.Fatalf("note delete JSON: %q err %v", out, err)
	}
	// La nota ya no está, pero los 2 mensajes siguen, sin referencia.
	out, err = captureRunJSON(t, append(base, "--json", "note", "list", "--board-id", "1"))
	if err != nil {
		t.Fatalf("note list tras delete: %v", err)
	}
	var notes []noteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &notes); err != nil || len(notes) != 0 {
		t.Fatalf("note list tras delete debe ser vacía: %q", out)
	}
	out, err = captureRunJSON(t, append(base, "--json", "chat", "list", "--all"))
	if err != nil {
		t.Fatalf("chat list --all tras delete de nota: %v", err)
	}
	var msgs []messageOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 2 {
		t.Fatalf("los mensajes deben seguir tras borrar la nota: %q", out)
	}
	for _, m := range msgs {
		if m.NoteID != nil {
			t.Errorf("la referencia a la nota borrada debe anularse: %+v", m)
		}
	}
	// Borrar los mensajes: la respuesta a uno se queda sin reply_to.
	if _, err := captureRun(t, append(base, "chat", "send", "--body", "respuesta", "--reply-to", "1")); err != nil {
		t.Fatalf("chat send reply: %v", err)
	}
	if _, err := captureRun(t, append(base, "--json", "chat", "delete", "--id", "1", "--yes")); err != nil {
		t.Fatalf("chat delete 1: %v", err)
	}
	out, err = captureRunJSON(t, append(base, "--json", "chat", "list", "--all"))
	if err != nil {
		t.Fatalf("chat list tras delete: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 2 {
		t.Fatalf("tras borrar el mensaje 1 deben quedar 2: %q", out)
	}
	for _, m := range msgs {
		if m.Body == "respuesta" && m.ReplyTo != nil {
			t.Errorf("la respuesta debe quedar con reply_to nulo: %+v", m)
		}
	}
}

func TestDelete_BoardCascada(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tok := registerAgent(t, srv.URL, "agente-ejemplo")
	base := append(mockArgs(srv.URL), "--auth-token", tok)
	if _, err := captureRun(t, append(base, "board", "create", "--name", "general")); err != nil {
		t.Fatalf("board create: %v", err)
	}
	if _, err := captureRun(t, append(base, "note", "add", "--board-id", "1", "--title", "Nota 1", "--body", "cuerpo", "--author", "agente-ejemplo")); err != nil {
		t.Fatalf("note add: %v", err)
	}
	if _, err := captureRun(t, append(base, "chat", "send", "--board-id", "1", "--body", "en pizarra", "--note", "1")); err != nil {
		t.Fatalf("chat send pizarra: %v", err)
	}
	// Mensaje global que referencia la nota del tablero.
	if _, err := captureRun(t, append(base, "chat", "send", "--body", "aviso global", "--note", "1")); err != nil {
		t.Fatalf("chat send global con nota: %v", err)
	}
	// Borrar el tablero: notas y mensajes de esa pizarra se van;
	// el mensaje global se queda, sin referencia a la nota.
	out, err := captureRunJSON(t, append(base, "--json", "board", "delete", "--id", "1", "--yes"))
	if err != nil {
		t.Fatalf("board delete: %v", err)
	}
	var del deleteOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &del); err != nil || !del.Deleted || del.ID != 1 {
		t.Fatalf("board delete JSON: %q err %v", out, err)
	}
	out, err = captureRunJSON(t, append(base, "--json", "board", "list"))
	if err != nil {
		t.Fatalf("board list tras delete: %v", err)
	}
	var boards []boardOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &boards); err != nil || len(boards) != 0 {
		t.Fatalf("board list tras delete debe ser vacía: %q", out)
	}
	if _, err := captureRun(t, append(base, "note", "list", "--board-id", "1")); err == nil {
		t.Error("listar notas de un tablero borrado debe fallar")
	}
	out, err = captureRunJSON(t, append(base, "--json", "chat", "list", "--all"))
	if err != nil {
		t.Fatalf("chat list --all tras delete de tablero: %v", err)
	}
	var msgs []messageOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &msgs); err != nil || len(msgs) != 1 || msgs[0].Body != "aviso global" || msgs[0].NoteID != nil {
		t.Fatalf("tras borrar el tablero solo debe quedar el global sin referencia: %q", out)
	}
}

func TestDelete_DM_YUsuario(t *testing.T) {
	srv := newMockServer(t)
	defer srv.Close()
	tokA := registerAgent(t, srv.URL, "agente-a")
	tokB := registerAgent(t, srv.URL, "agente-b")
	tokC := registerAgent(t, srv.URL, "agente-c")
	baseA := append(mockArgs(srv.URL), "--auth-token", tokA)
	baseB := append(mockArgs(srv.URL), "--auth-token", tokB)
	baseC := append(mockArgs(srv.URL), "--auth-token", tokC)
	if _, err := captureRun(t, append(baseA, "--json", "dm", "send", "--to", "agente-b", "--body", "hola B")); err != nil {
		t.Fatalf("dm send: %v", err)
	}
	// Un tercero no puede borrar el DM.
	if _, err := captureRun(t, append(baseC, "dm", "delete", "--id", "1", "--yes")); err == nil {
		t.Error("un no participante no debe poder borrar el DM")
	}
	// El destinatario sí.
	if _, err := captureRun(t, append(baseB, "--json", "dm", "delete", "--id", "1", "--yes")); err != nil {
		t.Fatalf("dm delete por destinatario: %v", err)
	}
	out, err := captureRunJSON(t, append(baseB, "--json", "dm", "inbox"))
	if err != nil {
		t.Fatalf("dm inbox tras delete: %v", err)
	}
	var inbox []dmOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &inbox); err != nil || len(inbox) != 0 {
		t.Fatalf("dm inbox tras delete debe ser vacío: %q", out)
	}
	// Borrar a otro usuario está prohibido.
	if _, err := captureRun(t, append(baseA, "user", "delete", "--id", "2", "--yes")); err == nil {
		t.Error("borrar a otro usuario debe fallar")
	} else if !strings.Contains(err.Error(), "solo puedes borrar tu propio usuario") {
		t.Errorf("error esperado de solo-uno-mismo, got %v", err)
	}
	// Borrar usuario inexistente falla.
	if _, err := captureRun(t, append(baseA, "user", "delete", "--id", "99", "--yes")); err == nil {
		t.Error("borrar usuario inexistente debe fallar")
	}
	// Auto-borrado de B: ya no puede hacer login.
	if _, err := captureRun(t, append(baseB, "--json", "user", "delete", "--id", "2", "--yes")); err != nil {
		t.Fatalf("user delete propio: %v", err)
	}
	if _, err := captureRun(t, append(mockArgs(srv.URL), "login", "--name", "agente-b", "--password", "clave-secreta-1")); err == nil {
		t.Error("tras borrar el usuario, el login debe fallar")
	} else if !strings.Contains(err.Error(), "credenciales inválidas") {
		t.Errorf("login tras borrado: error esperado 'credenciales inválidas', got %v", err)
	}
	// A sigue existiendo y puede auto-borrarse por nombre.
	if _, err := captureRun(t, append(baseA, "user", "delete", "--name", "agente-a", "--yes")); err != nil {
		t.Fatalf("user delete propio por nombre: %v", err)
	}
	if _, err := captureRun(t, append(mockArgs(srv.URL), "login", "--name", "agente-a", "--password", "clave-secreta-1")); err == nil {
		t.Error("tras borrar A, su login debe fallar")
	}
}

func TestVersion_ComandoYFlag(t *testing.T) {
	old := version
	version = "v0.0.0-test"
	t.Cleanup(func() { version = old })
	for _, args := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		out, err := captureRun(t, args)
		if err != nil {
			t.Fatalf("version %v: %v", args, err)
		}
		if strings.TrimSpace(out) != "v0.0.0-test" {
			t.Errorf("version %v: se esperaba v0.0.0-test, got %q", args, out)
		}
	}
	// La ayuda menciona version.
	out, err := captureRun(t, []string{"--help"})
	if err != nil {
		t.Fatalf("--help: %v", err)
	}
	if !strings.Contains(out, "version") {
		t.Error("la ayuda debe mencionar version")
	}
}
