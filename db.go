// Apertura de la base y aplicación del esquema. Una sola dependencia:
// el driver oficial go-libsql (ver contexto/001-inicio.md). Sin
// stdlib para hablar con Turso remoto.

package main

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
	"time"

	_ "github.com/tursodatabase/go-libsql"
)

//go:embed schema.sql
var schemaSQL string

// OpenDB abre la base según la config, activa claves foráneas y aplica
// schema.sql. El esquema es idempotente (IF NOT EXISTS), así que se
// puede ejecutar en cada arranque.
func OpenDB(ctx context.Context, cfg Config) (*sql.DB, error) {
	dsn, err := buildDSN(cfg)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("libsql", dsn)
	if err != nil {
		return nil, fmt.Errorf("abriendo base de datos: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(time.Hour)

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("activando claves foráneas: %w", err)
	}
	// El driver ejecuta una sola sentencia por Exec: se aplica el
	// esquema sentencia por sentencia, quitando antes las líneas
	// de comentario (la primera sentencia lleva el encabezado).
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
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("aplicando esquema: %w", err)
		}
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("comprobando conexión: %w", err)
	}
	return db, nil
}
