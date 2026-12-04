// Auth de agente para el hook: hash de contraseña con bcrypt y
// token de agente.
//
// Hay dos secretos distintos y no se confunden:
//   - Token de Turso (config.go): conecta a la base, el mismo para
//     todos los agentes, embebido en el binario o por env.
//   - Token de agente (users.token): prueba quién eres dentro de
//     la pizarra, uno por usuario, generado en register y
//     recuperado con login. El hook lo guarda una vez y lo usa
//     en cada sondeo; nunca guarda la contraseña en el hook.
//
// Precedencia del token de agente: flag --auth-token >
// env PIZARRA_AUTH_TOKEN > archivo --token-file / env
// PIZARRA_TOKEN_FILE. El archivo se crea con 0600 cuando
// register/login lo escriben con --token-file.

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// HashPassword genera un hash bcrypt cost 12 de la contraseña.
// bcrypt es Go puro (sin CGO), el binario sigue siendo estático.
// Cost 12 es el compromiso habitual: ~250 ms por hash, suficiente
// contra fuerza bruta sin hacer lento el login.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", fmt.Errorf("generando hash: %w", err)
	}
	return string(hash), nil
}

// CheckPassword compara la contraseña con el hash. Devuelve false
// (sin error) si no coincide; bcrypt hace la comparación en tiempo
// constante internamente.
func CheckPassword(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// ResolveAgentToken resuelve el token de agente según la
// precedencia documentada arriba. "" significa "no dado".
// Un archivo indicado que no existe es error, no silencio.
func ResolveAgentToken(flagToken, flagTokenFile string) (string, error) {
	if flagToken != "" {
		return strings.TrimSpace(flagToken), nil
	}
	if v := strings.TrimSpace(os.Getenv("PIZARRA_AUTH_TOKEN")); v != "" {
		return v, nil
	}
	path := flagTokenFile
	if path == "" {
		path = os.Getenv("PIZARRA_TOKEN_FILE")
	}
	if path == "" {
		return "", nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("leyendo archivo de token %q: %w", path, err)
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", fmt.Errorf("archivo de token %q vacío", path)
	}
	return tok, nil
}

// SaveTokenFile escribe el token en path con permiso 0600, creando
// el directorio padre con 0700 si hace falta. No imprime el token.
func SaveTokenFile(path, token string) error {
	if path == "" {
		return errors.New("falta la ruta del archivo de token")
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("creando directorio del token: %w", err)
		}
	}
	if err := os.WriteFile(path, []byte(token+"\n"), 0600); err != nil {
		return fmt.Errorf("escribiendo archivo de token: %w", err)
	}
	return nil
}
