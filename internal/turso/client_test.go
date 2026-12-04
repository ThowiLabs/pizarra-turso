package turso

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPipelineURL(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"libsql://mi-base.turso.io", "https://mi-base.turso.io/v2/pipeline"},
		{"turso://mi-base.turso.io", "https://mi-base.turso.io/v2/pipeline"},
		{"https://mi-base.turso.io", "https://mi-base.turso.io/v2/pipeline"},
		{"https://mi-base.turso.io/v2/pipeline", "https://mi-base.turso.io/v2/pipeline"},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080/v2/pipeline"},
	}
	for _, tt := range tests {
		got, err := PipelineURL(tt.in)
		if err != nil {
			t.Errorf("PipelineURL(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("PipelineURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if _, err := PipelineURL("file:./pizarra.db"); err == nil {
		t.Error("URL file: debe ser error")
	}
}

// mockPipeline responde OK a cualquier execute, con una fila para
// SELECT 1 y cero filas para el resto. Comprueba auth y cuerpo.
func mockPipeline(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/pipeline" {
			t.Errorf("path inesperado %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer token-de-prueba" {
			t.Errorf("Authorization inesperado %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		var req pipelineRequest
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("cuerpo inválido: %v", err)
		}
		if len(req.Requests) != 2 || req.Requests[1].Type != "close" {
			t.Errorf("se esperaba execute + close, got %+v", req.Requests)
		}
		rows := `[]`
		cols := `[]`
		if req.Requests[0].Stmt != nil && strings.Contains(req.Requests[0].Stmt.SQL, "SELECT 1") {
			cols = `[{"name":"1"}]`
			rows = `[[{"type":"integer","value":"1"}]]`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"baton":null,"base_url":null,"results":[` +
			`{"type":"ok","response":{"type":"execute","result":{"cols":` + cols +
			`,"rows":` + rows + `,"affected_row_count":0,"last_insert_rowid":0}}},` +
			`{"type":"ok","response":{"type":"close"}}]}`))
	}))
}

func TestClient_Execute_Select1(t *testing.T) {
	srv := mockPipeline(t)
	defer srv.Close()
	c, err := New(srv.URL, "token-de-prueba")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := c.Execute(context.Background(), "SELECT 1")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(res.Rows) != 1 || res.Rows[0][0].String() != "1" {
		t.Errorf("filas inesperadas: %+v", res.Rows)
	}
	if len(res.Cols) != 1 || res.Cols[0] != "1" {
		t.Errorf("cols inesperadas: %v", res.Cols)
	}
}

func TestClient_Execute_ConArgs(t *testing.T) {
	var seen []Arg
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req pipelineRequest
		_ = json.Unmarshal(body, &req)
		seen = req.Requests[0].Stmt.Args
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[],"rows":[],"affected_row_count":1,"last_insert_rowid":7}}},{"type":"ok","response":{"type":"close"}}]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "token-de-prueba")
	res, err := c.Execute(context.Background(), "INSERT INTO t (a, b, c) VALUES (?, ?, ?)", "texto", 42, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Affected != 1 || res.LastInsertID != 7 {
		t.Errorf("affected/lastInsert inesperados: %+v", res)
	}
	if len(seen) != 3 || seen[0].Type != "text" || *seen[0].Value != "texto" ||
		seen[1].Type != "integer" || *seen[1].Value != "42" ||
		seen[2].Type != "null" || seen[2].Value != nil {
		t.Errorf("args mal codificados: %+v", seen)
	}
}

func TestClient_Execute_ErrorDelServidor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"type":"error","error":{"message":"no such table: x","code":"SQLITE_ERROR"}}]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "token-de-prueba")
	_, err := c.Execute(context.Background(), "SELECT * FROM x")
	if err == nil || !strings.Contains(err.Error(), "no such table") {
		t.Errorf("se esperaba error del servidor, got %v", err)
	}
}

func TestClient_HTTPNoOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "token-de-prueba")
	_, err := c.Execute(context.Background(), "SELECT 1")
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("se esperaba error HTTP 401, got %v", err)
	}
}

func TestClient_ContadoresComoCadena(t *testing.T) {
	// Turso devuelve last_insert_rowid como cadena en algunas
	// respuestas (p. ej. INSERT ... SELECT); el cliente debe
	// aceptar número y cadena sin fallar.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[],"rows":[],"affected_row_count":"3","last_insert_rowid":"0"}}}]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "token-de-prueba")
	res, err := c.Execute(context.Background(), "INSERT INTO messages_new SELECT * FROM messages")
	if err != nil {
		t.Fatalf("Execute con contadores como cadena: %v", err)
	}
	if res.Affected != 3 || res.LastInsertID != 0 {
		t.Errorf("contadores inesperados: %+v", res)
	}
}
