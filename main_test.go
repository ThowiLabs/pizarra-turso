package main

import (
	"context"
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
		{"válido simple", "muse", false},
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
		t.Errorf("tokens inválidos o repetidos: %q %q", a, b)
	}
}

func TestResolveConfig_LocalPorDefecto(t *testing.T) {
	t.Setenv("TURSO_DATABASE_URL", "")
	t.Setenv("TURSO_AUTH_TOKEN", "")
	oldURL, oldToken := tursoURL, tursoToken
	tursoURL, tursoToken = "", ""
	defer func() { tursoURL, tursoToken = oldURL, oldToken }()

	cfg, err := ResolveConfig()
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}
	if cfg.URL != "file:./pizarra.db" || cfg.Token != "" || cfg.IsRemote() {
		t.Errorf("config local inesperada: %+v", cfg)
	}
}

func TestResolveConfig_RemotaSinTokenEsError(t *testing.T) {
	t.Setenv("TURSO_DATABASE_URL", "libsql://ejemplo.turso.io")
	t.Setenv("TURSO_AUTH_TOKEN", "")
	oldURL, oldToken := tursoURL, tursoToken
	tursoURL, tursoToken = "", ""
	defer func() { tursoURL, tursoToken = oldURL, oldToken }()

	if _, err := ResolveConfig(); err == nil {
		t.Error("URL remota sin token debe ser error, no fallback silencioso a local")
	}
}

func TestBuildDSN_LocalSinCambios(t *testing.T) {
	dsn, err := buildDSN(Config{URL: "file:./pizarra.db"})
	if err != nil || dsn != "file:./pizarra.db" {
		t.Errorf("DSN local inesperado: %q, err %v", dsn, err)
	}
}

// Test de integración local: abre una base libSQL en archivo temporal,
// aplica el esquema y comprueba el ciclo usuario -> tablero -> nota ->
// mensaje, más la unicidad de nombres de usuario.
func TestOpenLocalDB_EsquemaYRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{URL: "file:" + filepath.Join(dir, "test.db")}
	db, err := OpenDB(context.Background(), cfg)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	defer db.Close()
	ctx := context.Background()

	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (name, password_hash, token) VALUES (?, ?, ?)",
		"muse", "hash-de-prueba", "token-de-prueba"); err != nil {
		t.Fatalf("insert usuario: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO users (name, password_hash, token) VALUES (?, ?, ?)",
		"muse", "otro-hash", "otro-token"); err == nil {
		t.Error("nombre de usuario duplicado debe violar UNIQUE")
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO boards (name) VALUES (?)", "general"); err != nil {
		t.Fatalf("insert tablero: %v", err)
	}
	res, err := db.ExecContext(ctx,
		"INSERT INTO notes (board_id, title, body, author) VALUES (1, ?, ?, ?)",
		"Primera nota", "cuerpo", "muse")
	if err != nil {
		t.Fatalf("insert nota: %v", err)
	}
	noteID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId nota: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO messages (board_id, author, body, note_id, note_board)
		 VALUES (1, ?, ?, ?, ?)`, "muse", "hola", noteID, "general"); err != nil {
		t.Fatalf("insert mensaje: %v", err)
	}

	var counts [3]int
	for i, q := range []string{
		"SELECT COUNT(*) FROM users",
		"SELECT COUNT(*) FROM notes",
		"SELECT COUNT(*) FROM messages",
	} {
		if err := db.QueryRowContext(ctx, q).Scan(&counts[i]); err != nil {
			t.Fatalf("conteo %d: %v", i, err)
		}
	}
	if counts != [3]int{1, 1, 1} {
		t.Errorf("conteos inesperados: %v", counts)
	}
}
