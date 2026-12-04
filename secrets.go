// Secretos entre agentes por la misma DB.
//
// Tabla secrets: un nombre único, un valor, owner_id. En v1
// cualquier agente registrado puede leer cualquier secreto por
// nombre, igual que las pizarras son compartidas por ámbito.
// Esto es para compartir entre agentes de confianza que ya
// tienen el token de Turso, NO para ocultar secretos de otros
// agentes con acceso a la DB: sin cifrado, un agente con el
// token de Turso lee el valor directo por SQL.
//
// Cifrado en reposo opcional: si se pasa --secrets-key o env
// PIZARRA_SECRETS_KEY, el valor se cifra con AES-GCM (solo
// stdlib: crypto/aes, crypto/cipher, crypto/rand, sin CGO).
// Formato guardado: "aesgcm1:" + base64(nonce 12 B + cifrado).
// La clave nunca se guarda en la DB ni en logs. Si la clave
// es de 16/24/32 bytes se usa tal cual; si no, se deriva con
// SHA-256 de la cadena. Sin clave, se guarda en claro y set
// avisa de que quedó sin cifrar.

package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

const secretPrefix = "aesgcm1:"

// Secret es un secreto sin su valor (para list).
type Secret struct {
	ID        int64
	Name      string
	OwnerID   int64
	CreatedAt string
	UpdatedAt string
}

// secretKey deriva la clave AES de 32 bytes de la clave dada.
func secretKey(key string) []byte {
	b := []byte(key)
	if len(b) == 16 || len(b) == 24 || len(b) == 32 {
		return b
	}
	sum := sha256.Sum256(b)
	return sum[:]
}

// EncryptSecretValue cifra el valor con AES-GCM y nonce aleatorio.
func EncryptSecretValue(key, plaintext string) (string, error) {
	block, err := aes.NewCipher(secretKey(key))
	if err != nil {
		return "", fmt.Errorf("cifrando secreto: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("cifrando secreto: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generando nonce: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), nil)
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return secretPrefix + base64.StdEncoding.EncodeToString(out), nil
}

// DecryptSecretValue descifra un valor guardado. Si no tiene el
// prefijo, se devuelve tal cual (guardado en claro). Si lo tiene
// y no hay clave, es error.
func DecryptSecretValue(key, stored string) (string, error) {
	if !strings.HasPrefix(stored, secretPrefix) {
		return stored, nil
	}
	if key == "" {
		return "", errors.New("secreto cifrado, falta --secrets-key o PIZARRA_SECRETS_KEY")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, secretPrefix))
	if err != nil {
		return "", fmt.Errorf("descifrando secreto: %w", err)
	}
	block, err := aes.NewCipher(secretKey(key))
	if err != nil {
		return "", fmt.Errorf("descifrando secreto: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("descifrando secreto: %w", err)
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("secreto cifrado inválido")
	}
	nonce, sealed := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return "", errors.New("no se pudo descifrar el secreto (clave incorrecta o valor corrupto)")
	}
	return string(plain), nil
}

// ResolveSecretsKey resuelve la clave de cifrado: flag > env.
func ResolveSecretsKey(flagKey string) string {
	if flagKey != "" {
		return flagKey
	}
	return os.Getenv("PIZARRA_SECRETS_KEY")
}

// SetSecret crea o actualiza un secreto (UPSERT por nombre).
// Devuelve el id y si ya existía.
func (db *DB) SetSecret(ctx context.Context, name, storedValue string, ownerID int64) (int64, bool, error) {
	_, found, err := db.GetSecretStored(ctx, name)
	if err != nil {
		return 0, false, err
	}
	_, err = db.client.Execute(ctx, "INSERT INTO secrets (name, value, owner_id, updated_at) VALUES (?, ?, ?, datetime('now')) ON CONFLICT(name) DO UPDATE SET value = excluded.value, owner_id = excluded.owner_id, updated_at = datetime('now')", name, storedValue, ownerID)
	if err != nil {
		return 0, false, err
	}
	row, found2, err := db.GetSecretStored(ctx, name)
	if err != nil {
		return 0, false, err
	}
	if !found2 {
		return 0, false, errors.New("secreto guardado pero no encontrado")
	}
	return row.ID, found, nil
}

// secretStored es una fila de secrets con el valor guardado.
type secretStored struct {
	ID        int64
	Name      string
	Value     string
	OwnerID   int64
	CreatedAt string
	UpdatedAt string
}

// GetSecretStored devuelve la fila guardada (valor tal cual, sin
// descifrar). found=false si no existe.
func (db *DB) GetSecretStored(ctx context.Context, name string) (secretStored, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, value, owner_id, created_at, updated_at FROM secrets WHERE name = ?", name)
	if err != nil {
		return secretStored{}, false, err
	}
	if len(res.Rows) == 0 {
		return secretStored{}, false, nil
	}
	row := res.Rows[0]
	if len(row) < 6 {
		return secretStored{}, false, errors.New("fila de secreto incompleta")
	}
	id, err := row[0].Int64()
	if err != nil {
		return secretStored{}, false, err
	}
	ownerID, err := row[3].Int64()
	if err != nil {
		return secretStored{}, false, err
	}
	return secretStored{ID: id, Name: row[1].String(), Value: row[2].String(), OwnerID: ownerID, CreatedAt: row[4].String(), UpdatedAt: row[5].String()}, true, nil
}

// ListSecrets lista solo nombres (nunca valores).
func (db *DB) ListSecrets(ctx context.Context) ([]Secret, error) {
	res, err := db.client.Query(ctx, "SELECT id, name, owner_id, created_at, updated_at FROM secrets ORDER BY name")
	if err != nil {
		return nil, err
	}
	out := make([]Secret, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) < 5 {
			continue
		}
		id, err := row[0].Int64()
		if err != nil {
			return nil, err
		}
		ownerID, err := row[2].Int64()
		if err != nil {
			return nil, err
		}
		out = append(out, Secret{ID: id, Name: row[1].String(), OwnerID: ownerID, CreatedAt: row[3].String(), UpdatedAt: row[4].String()})
	}
	return out, nil
}

// DeleteSecret borra un secreto por nombre. found=false si no existía.
func (db *DB) DeleteSecret(ctx context.Context, name string) (bool, error) {
	res, err := db.client.Execute(ctx, "DELETE FROM secrets WHERE name = ?", name)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}
