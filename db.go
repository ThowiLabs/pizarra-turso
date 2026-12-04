// Apertura de la base y aplicación del esquema, sobre el cliente
// HTTP de internal/turso. Sin driver SQL: cada sentencia es una
// llamada POST a /v2/pipeline.

package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"pizarra-turso/internal/turso"
)

//go:embed schema.sql
var schemaSQL string

// DB es la conexión lógica a Turso (cliente HTTP sin estado).
type DB struct {
	client *turso.Client
}

// OpenDB crea el cliente, comprueba la conexión con SELECT 1 y aplica
// schema.sql sentencia por sentencia. El esquema es idempotente
// (IF NOT EXISTS).
func OpenDB(ctx context.Context, cfg Config) (*DB, error) {
	if !cfg.IsRemote() {
		return nil, errors.New("modo local no soportado en este build estático: configura TURSO_DATABASE_URL con una base Turso")
	}
	client, err := turso.New(cfg.URL, cfg.Token)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := client.Execute(ctx, "SELECT 1"); err != nil {
		return nil, fmt.Errorf("comprobando conexión: %w", err)
	}
	if err := ApplySchema(ctx, client); err != nil {
		return nil, err
	}
	return &DB{client: client}, nil
}

// ApplySchema ejecuta cada sentencia de schema.sql. Separa por ";"
// tras quitar las líneas de comentario del encabezado.
func ApplySchema(ctx context.Context, client *turso.Client) error {
	var cleaned strings.Builder
	for _, line := range strings.Split(schemaSQL, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		cleaned.WriteString(line)
		cleaned.WriteString("\n")
	}
	for _, stmt := range strings.Split(cleaned.String(), ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := client.Execute(ctx, stmt); err != nil {
			return fmt.Errorf("aplicando esquema (%s): %w", truncateStmt(stmt), err)
		}
	}
	return nil
}

func truncateStmt(s string) string {
	if len(s) > 60 {
		return s[:60] + "…"
	}
	return s
}

// ListBoards devuelve los tableros ordenados por id.
func (db *DB) ListBoards(ctx context.Context) ([]Board, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, created_at FROM boards ORDER BY id")
	if err != nil {
		return nil, err
	}
	boards := make([]Board, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) < 3 {
			continue
		}
		id, err := row[0].Int64()
		if err != nil {
			return nil, fmt.Errorf("leyendo id de tablero: %w", err)
		}
		boards = append(boards, Board{ID: id, Name: row[1].String(), CreatedAt: row[2].String()})
	}
	return boards, nil
}

// Board es un tablero.
type Board struct {
	ID        int64
	Name      string
	CreatedAt string
}
