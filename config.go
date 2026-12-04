// Configuración: URL y token de Turso.
//
// Precedencia (de mayor a menor):
//  1. Flags --url y --token del comando.
//  2. Variables de entorno TURSO_DATABASE_URL y TURSO_AUTH_TOKEN.
//  3. Valores embebidos en compilación con -ldflags
//     -X main.tursoURL=... -X main.tursoToken=...
//  4. Archivo local file:./pizarra.db (valor por defecto).
//
// El token nunca se registra en logs. Una URL remota sin token es
// error: no se cae en silencio al archivo local. El modo local no
// tiene motor en este build estático (sin SQLite embebido): si la
// config resuelve a file:, abrir la base devuelve error y hay que
// configurar una URL de Turso.

package main

import (
	"errors"
	"os"
	"strings"
)

// Valores embebidos por -ldflags en compilación. Vacíos por defecto.
var (
	tursoURL   string
	tursoToken string
)

// Config agrupa lo necesario para abrir la base.
type Config struct {
	URL   string
	Token string
}

// IsRemote indica si la base es Turso remota.
func (c Config) IsRemote() bool {
	return strings.HasPrefix(c.URL, "libsql://") ||
		strings.HasPrefix(c.URL, "turso://") ||
		strings.HasPrefix(c.URL, "https://") ||
		strings.HasPrefix(c.URL, "http://")
}

// ResolveConfig aplica la precedencia documentada arriba. Los flags
// llegan ya extraídos por el CLI; "" significa "no dado".
func ResolveConfig(flagURL, flagToken string) (Config, error) {
	cfg := Config{URL: firstNonEmpty(flagURL, os.Getenv("TURSO_DATABASE_URL"), tursoURL, "file:./pizarra.db")}
	cfg.Token = firstNonEmpty(flagToken, os.Getenv("TURSO_AUTH_TOKEN"), tursoToken)
	if cfg.IsRemote() && cfg.Token == "" {
		return Config{}, errors.New("falta el token: usa --token o TURSO_AUTH_TOKEN")
	}
	return cfg, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
