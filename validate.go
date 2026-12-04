// Validaciones de entrada y generación de tokens. Sin dependencias:
// stdlib únicamente. Los límites viven aquí, no repartidos por el CLI.

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

const (
	maxNameLen     = 64
	maxTitleLen    = 200
	maxBodyLen     = 20000
	minPasswordLen = 8
	maxPasswordLen = 128
)

// ValidateName valida nombres de usuario y de tablero: 1-64 caracteres,
// letras, dígitos, guion y guion bajo. Sin espacios ni caracteres de control.
func ValidateName(name string) error {
	if len(name) == 0 || len(name) > maxNameLen {
		return fmt.Errorf("el nombre debe tener entre 1 y %d caracteres", maxNameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return errors.New("el nombre no admite espacios ni caracteres de control")
		}
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
			return fmt.Errorf("el nombre no admite el carácter %q", r)
		}
	}
	return nil
}

// ValidatePassword valida longitud mínima y máxima. El hash (bcrypt o
// argon2id) se decide en la tarea 02; aquí solo se valida la entrada.
func ValidatePassword(password string) error {
	if len(password) < minPasswordLen {
		return fmt.Errorf("la contraseña debe tener al menos %d caracteres", minPasswordLen)
	}
	if len(password) > maxPasswordLen {
		return fmt.Errorf("la contraseña debe tener como máximo %d caracteres", maxPasswordLen)
	}
	return nil
}

// ValidateTitle valida el título de una nota: no vacío, máx 200.
func ValidateTitle(title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("el título no puede estar vacío")
	}
	if len(title) > maxTitleLen {
		return fmt.Errorf("el título debe tener como máximo %d caracteres", maxTitleLen)
	}
	return nil
}

// ValidateBody valida cuerpo de nota y de mensaje de chat: no vacío,
// máx 20000 caracteres (límite de ThowiLabs-MCP para mensajes).
func ValidateBody(body string) error {
	if strings.TrimSpace(body) == "" {
		return errors.New("el cuerpo no puede estar vacío")
	}
	if len(body) > maxBodyLen {
		return fmt.Errorf("el cuerpo debe tener como máximo %d caracteres", maxBodyLen)
	}
	return nil
}

// GenerateToken genera un token de agente de 32 bytes aleatorios
// (crypto/rand) en hexadecimal. No es un JWT: es un secreto opaco que
// se guarda en users.token y se compara en tiempo constante en la
// tarea 02.
func GenerateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generando token: %w", err)
	}
	return hex.EncodeToString(b), nil
}
