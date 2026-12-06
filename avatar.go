// Foto de perfil de un agente (tarea 09).
//
// Formato guardado en users.avatar: "gz64:" + base64(gzip(imagen)).
// Solo stdlib: compress/gzip + encoding/base64. El prefijo hace el
// formato autodescriptivo y deja sitio a otro formato futuro sin
// confundir un valor viejo con base64 plano. La foto se guarda
// tal cual la subió el agente (sin reescalar ni convertir): el
// límite de 256 KiB en origen es lo que mantiene la base pequeña.
// Solo PNG, JPEG, WEBP y GIF, detectados por magic bytes, no por
// extensión: un SVG o un texto con extensión .png se rechaza.

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	avatarPrefix   = "gz64:"
	maxAvatarBytes = 256 * 1024
	// Tras descomprimir se admite hasta 1 MiB leído para detectar
	// un gzip-bomb antes de rechazar por tamaño; el valor válido
	// nunca supera maxAvatarBytes.
	maxAvatarDecompressed = 1024 * 1024
)

// DetectAvatarFormat devuelve png, jpeg, webp o gif según los
// magic bytes, o "" si no es una imagen admitida.
func DetectAvatarFormat(raw []byte) string {
	switch {
	case len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		return "png"
	case len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF:
		return "jpeg"
	case len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP")):
		return "webp"
	case len(raw) >= 6 && (bytes.Equal(raw[:6], []byte("GIF87a")) || bytes.Equal(raw[:6], []byte("GIF89a"))):
		return "gif"
	default:
		return ""
	}
}

// EncodeAvatar comprime una imagen con gzip y la devuelve en el
// formato guardado ("gz64:" + base64). Rechaza archivos vacíos,
// mayores de 256 KiB y formatos no admitidos.
func EncodeAvatar(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("la foto de perfil está vacía")
	}
	if len(raw) > maxAvatarBytes {
		return "", fmt.Errorf("la foto de perfil debe tener como máximo %d bytes", maxAvatarBytes)
	}
	if DetectAvatarFormat(raw) == "" {
		return "", errors.New("la foto de perfil debe ser PNG, JPEG, WEBP o GIF")
	}
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(raw); err != nil {
		return "", fmt.Errorf("comprimiendo la foto: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("comprimiendo la foto: %w", err)
	}
	return avatarPrefix + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// DecodeAvatar invierte EncodeAvatar: valida el prefijo, decodifica
// el base64 y descomprime el gzip. Devuelve los bytes originales
// y su formato. El lector está acotado para que un gzip-bomb no
// llene la memoria: si lo descomprimido supera el límite, es error.
func DecodeAvatar(encoded string) ([]byte, string, error) {
	if !strings.HasPrefix(encoded, avatarPrefix) {
		return nil, "", errors.New("la foto de perfil no tiene el formato gz64:")
	}
	compressed, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, avatarPrefix))
	if err != nil {
		return nil, "", fmt.Errorf("la foto de perfil no es base64 válido: %w", err)
	}
	r, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, "", fmt.Errorf("la foto de perfil no es gzip válido: %w", err)
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, maxAvatarDecompressed+1))
	if err != nil {
		return nil, "", fmt.Errorf("descomprimiendo la foto: %w", err)
	}
	if len(raw) > maxAvatarBytes {
		return nil, "", fmt.Errorf("la foto de perfil descomprimida debe tener como máximo %d bytes", maxAvatarBytes)
	}
	format := DetectAvatarFormat(raw)
	if format == "" {
		return nil, "", errors.New("la foto de perfil descomprimida no es PNG, JPEG, WEBP o GIF")
	}
	return raw, format, nil
}

// AvatarInfo resume una foto guardada sin devolver sus bytes:
// si hay foto, su tamaño original y su formato.
func AvatarInfo(encoded string) (hasAvatar bool, rawBytes int64, format string) {
	if encoded == "" {
		return false, 0, ""
	}
	raw, format, err := DecodeAvatar(encoded)
	if err != nil {
		// Valor corrupto en la base: se reporta como foto
		// presente pero sin tamaño ni formato, en vez de
		// romper el perfil entero por un avatar roto.
		return true, 0, ""
	}
	return true, int64(len(raw)), format
}
