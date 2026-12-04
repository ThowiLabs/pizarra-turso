// Registros de archivos compartidos (tarea 04).
//
// Tabla shares: un código corto (8 caracteres) por archivo subido,
// con el provider que lo aloja, la URL real, el nombre, el tamaño,
// la contraseña del zip cifrado y el sha256 del blob subido. El
// código es lo único que un agente pasa a otro; el CLI resuelve el
// resto desde Turso. Como las pizarras y los secretos, shares es
// compartida: cualquier agente registrado puede leer un registro
// por código. La contraseña se guarda en la base para que el
// receptor pueda descargar y descifrar solo con el código.

package main

import (
	"context"
	"errors"
	"fmt"

	"pizarra-turso/internal/turso"
)

// Share es un registro de archivo compartido.
type Share struct {
	ID        int64
	Code      string
	Provider  string
	URL       string
	FileID    string
	FileName  string
	SizeBytes int64
	Password  string
	SHA256    string
	CreatedAt string
}

func scanShare(row []turso.Value) (Share, error) {
	if len(row) < 10 {
		return Share{}, errors.New("fila de share incompleta")
	}
	id, err := row[0].Int64()
	if err != nil {
		return Share{}, err
	}
	size, err := row[6].Int64()
	if err != nil {
		return Share{}, err
	}
	return Share{
		ID: id, Code: row[1].String(), Provider: row[2].String(),
		URL: row[3].String(), FileID: row[4].String(),
		FileName: row[5].String(), SizeBytes: size,
		Password: row[7].String(), SHA256: row[8].String(),
		CreatedAt: row[9].String(),
	}, nil
}

// CreateShare inserta un registro. El código debe ser único.
func (db *DB) CreateShare(ctx context.Context, s Share) (Share, error) {
	res, err := db.client.Execute(ctx, "INSERT INTO shares (code, provider, url, file_id, file_name, size_bytes, password, sha256) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", s.Code, s.Provider, s.URL, s.FileID, s.FileName, s.SizeBytes, s.Password, s.SHA256)
	if err != nil {
		if isUniqueErr(err) {
			return Share{}, fmt.Errorf("código de share %q ya existe", s.Code)
		}
		return Share{}, err
	}
	if res.Affected != 1 {
		return Share{}, errors.New("creación de share sin efecto")
	}
	got, found, err := db.GetShareByCode(ctx, s.Code)
	if err != nil {
		return Share{}, err
	}
	if !found {
		return Share{}, errors.New("share creado pero no encontrado")
	}
	return got, nil
}

// GetShareByCode busca un share por su código corto.
func (db *DB) GetShareByCode(ctx context.Context, code string) (Share, bool, error) {
	res, err := db.client.Query(ctx, "SELECT id, code, provider, url, file_id, file_name, size_bytes, password, sha256, created_at FROM shares WHERE code = ?", code)
	if err != nil {
		return Share{}, false, err
	}
	if len(res.Rows) == 0 {
		return Share{}, false, nil
	}
	s, err := scanShare(res.Rows[0])
	if err != nil {
		return Share{}, false, err
	}
	return s, true, nil
}

// ListShares lista los shares ordenados por id.
func (db *DB) ListShares(ctx context.Context) ([]Share, error) {
	res, err := db.client.Query(ctx, "SELECT id, code, provider, url, file_id, file_name, size_bytes, password, sha256, created_at FROM shares ORDER BY id")
	if err != nil {
		return nil, err
	}
	out := make([]Share, 0, len(res.Rows))
	for _, row := range res.Rows {
		s, err := scanShare(row)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// DeleteShareByCode borra el registro de Turso por código.
// No borra el archivo remoto: los providers de la cadena no
// ofrecen borrado simple por API sin cuenta (ver share.go).
// Devuelve found=false si no existe.
func (db *DB) DeleteShareByCode(ctx context.Context, code string) (bool, error) {
	res, err := db.client.Execute(ctx, "DELETE FROM shares WHERE code = ?", code)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}
