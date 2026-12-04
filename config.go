// Configuración: URL y token de Turso.
//
// Precedencia (de mayor a menor):
//  1. Valores embebidos en compilación con -ldflags
//     -X main.tursoURL=... -X main.tursoToken=...
//  2. Variables de entorno TURSO_DATABASE_URL y TURSO_AUTH_TOKEN.
//  3. Fallback local file:./pizarra.db, sin token, para tests y
//     desarrollo sin credenciales.
//
// El token nunca se registra en logs. Una URL remota sin token es
// error: no se cae en silencio al archivo local.

package main

import (
	"errors"
	"fmt"
	"net/url"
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

// IsRemote indica si la base es Turso remota (libsql:// o https://).
func (c Config) IsRemote() bool {
	return strings.HasPrefix(c.URL, "libsql://") || strings.HasPrefix(c.URL, "https://")
}

// ResolveConfig aplica la precedencia documentada arriba.
func ResolveConfig() (Config, error) {
	cfg := Config{URL: tursoURL, Token: tursoToken}
	if cfg.URL == "" {
		cfg.URL = os.Getenv("TURSO_DATABASE_URL")
	}
	if cfg.Token == "" {
		cfg.Token = os.Getenv("TURSO_AUTH_TOKEN")
	}
	if cfg.URL == "" {
		cfg.URL = "file:./pizarra.db"
	}
	if cfg.IsRemote() && cfg.Token == "" {
		return Config{}, errors.New("falta TURSO_AUTH_TOKEN para la base remota")
	}
	if cfg.IsRemote() && cfg.URL == "file:./pizarra.db" {
		return Config{}, errors.New("configuración inválida")
	}
	return cfg, nil
}

// buildDSN construye el DSN del driver go-libsql. El token viaja como
// parámetro authToken; nunca se imprime ni se registra.
func buildDSN(cfg Config) (string, error) {
	if !cfg.IsRemote() {
		return cfg.URL, nil
	}
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return "", fmt.Errorf("URL de Turso inválida: %w", err)
	}
	q := u.Query()
	q.Set("authToken", cfg.Token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}
