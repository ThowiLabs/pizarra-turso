package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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

// resetLDFlags deja los valores embebidos vacíos durante el test.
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

	// Flag gana a env.
	cfg, err := ResolveConfig("libsql://desde-flag.turso.io", "token-flag")
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}
	if cfg.URL != "libsql://desde-flag.turso.io" || cfg.Token != "token-flag" {
		t.Errorf("flag debe ganar: %+v", cfg)
	}
	// Env gana a ldflags.
	cfg, err = ResolveConfig("", "")
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}
	if cfg.URL != "libsql://desde-env.turso.io" || cfg.Token != "token-env" {
		t.Errorf("env debe ganar a ldflags: %+v", cfg)
	}
	// ldflags cuando no hay flag ni env.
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
	// Sin nada: archivo local.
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

// mockTurso responde OK a cualquier execute. Para SELECT de tableros
// devuelve una fila, para el resto cero filas.
func mockTurso(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Requests []struct {
				Stmt *struct {
					SQL string `json:"sql"`
				} `json:"stmt"`
			} `json:"requests"`
		}
		_ = json.Unmarshal(body, &req)
		rows := `[]`
		cols := `[]`
		if len(req.Requests) > 0 && req.Requests[0].Stmt != nil &&
			strings.Contains(req.Requests[0].Stmt.SQL, "FROM boards") {
			cols = `[{"name":"id"},{"name":"name"},{"name":"created_at"}]`
			rows = `[[{"type":"integer","value":"1"},{"type":"text","value":"general"},{"type":"text","value":"2026-12-04 00:00:00"}]]`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":` + cols +
			`,"rows":` + rows + `,"affected_row_count":0,"last_insert_rowid":0}}},{"type":"ok","response":{"type":"close"}}]}`))
	}))
}

func TestOpenDB_LocalEsError(t *testing.T) {
	if _, err := OpenDB(context.Background(), Config{URL: "file:./pizarra.db"}); err == nil {
		t.Error("modo local debe ser error en el build estático")
	}
}

func TestOpenDB_AplicaEsquemaYBoardList(t *testing.T) {
	srv := mockTurso(t)
	defer srv.Close()
	db, err := OpenDB(context.Background(), Config{URL: srv.URL, Token: "token-de-prueba"})
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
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
	srv := mockTurso(t)
	defer srv.Close()
	if err := run(context.Background(), []string{"--url", srv.URL, "--token", "token-de-prueba", "board", "list"}); err != nil {
		t.Errorf("run board list: %v", err)
	}
	if err := run(context.Background(), []string{"--help"}); err != nil {
		t.Errorf("run --help: %v", err)
	}
}
