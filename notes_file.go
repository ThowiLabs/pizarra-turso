// Bajar, editar y subir notas como archivos .md (tarea 06).
//
// Flujo tipo GitHub, seguro por defecto:
//   note checkout --id <id> --out <nota.md>   baja la nota con
//     un frontmatter (id, board_id, version, content_hash,
//     title, author, updated_at) y luego el cuerpo.
//   note checkin <nota.md>   sube solo si nadie la tocó desde
//     que se bajó (misma versión y mismo hash). Si alguien la
//     tocó, bloquea la subida y devuelve el diff; nunca
//     sobrescribe en silencio.
//   --merge fusiona a 3 bandas si los cambios no se solapan;
//   --download-new baja la versión actual a otro archivo;
//   --force --yes reemplaza la actual tras ver el diff.
// La base de la fusión es la foto de la versión del frontmatter
// en note_history (la deja la migración y cada edición).

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// noteFileMeta es el frontmatter de un .md de nota.
type noteFileMeta struct {
	ID          int64
	BoardID     int64
	Version     int64
	ContentHash string
	Title       string
	Author      string
	UpdatedAt   string
}

// formatNoteFile renderiza una nota como .md con frontmatter.
func formatNoteFile(n Note) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: %d\n", n.ID)
	fmt.Fprintf(&b, "board_id: %d\n", n.BoardID)
	fmt.Fprintf(&b, "version: %d\n", n.Version)
	fmt.Fprintf(&b, "content_hash: %s\n", n.ContentHash)
	fmt.Fprintf(&b, "title: %s\n", n.Title)
	fmt.Fprintf(&b, "author: %s\n", n.Author)
	fmt.Fprintf(&b, "updated_at: %s\n", n.UpdatedAt)
	b.WriteString("---\n")
	b.WriteString(n.Body)
	return b.String()
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// parseNoteFile separa frontmatter y cuerpo. Sin frontmatter
// válido, o sin id/version/hash/título, es error: no se adivina
// a qué nota pertenece el archivo.
func parseNoteFile(data []byte) (noteFileMeta, string, error) {
	var fm noteFileMeta
	text := string(data)
	if !strings.HasPrefix(text, "---\n") {
		return fm, "", errors.New("el archivo no tiene frontmatter (debe empezar con --- y ser un checkout de note)")
	}
	rest := text[len("---\n"):]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		// El cierre puede ser la última línea sin salto extra.
		if strings.HasSuffix(rest, "\n---") {
			end = len(rest) - len("\n---")
		} else {
			return fm, "", errors.New("frontmatter sin cierre (falta la línea ---)")
		}
	}
	head := rest[:end]
	body := rest[end+len("\n---\n"):]
	if strings.HasSuffix(rest, "\n---") && end == len(rest)-len("\n---") {
		body = ""
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(head, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			return fm, "", fmt.Errorf("línea de frontmatter inválida: %q", line)
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		seen[key] = true
		var err error
		switch key {
		case "id":
			fm.ID, err = strconv.ParseInt(val, 10, 64)
			if err != nil || fm.ID <= 0 {
				return fm, "", fmt.Errorf("frontmatter inválido: id %q", val)
			}
		case "board_id":
			fm.BoardID, err = strconv.ParseInt(val, 10, 64)
			if err != nil || fm.BoardID <= 0 {
				return fm, "", fmt.Errorf("frontmatter inválido: board_id %q", val)
			}
		case "version":
			fm.Version, err = strconv.ParseInt(val, 10, 64)
			if err != nil || fm.Version <= 0 {
				return fm, "", fmt.Errorf("frontmatter inválido: version %q", val)
			}
		case "content_hash":
			fm.ContentHash = val
		case "title":
			fm.Title = val
		case "author":
			fm.Author = val
		case "updated_at":
			fm.UpdatedAt = val
		default:
			return fm, "", fmt.Errorf("campo de frontmatter desconocido: %q", key)
		}
	}
	if !seen["id"] || !seen["version"] || !seen["content_hash"] || !seen["title"] {
		return fm, "", errors.New("frontmatter incompleto: faltan id, version, content_hash o title")
	}
	if !isHex64(fm.ContentHash) {
		return fm, "", errors.New("frontmatter inválido: content_hash no es un SHA-256 en hex")
	}
	// El cuerpo se devuelve tal cual (formatNoteFile lo escribe
	// tal cual), para que el round-trip checkout/checkin sea
	// exacto y un checkin sin cambios no dé falso conflicto.
	return fm, body, nil
}

// checkoutPath es la ruta de la copia de la versión actual:
// <nota>.nueva.md (sin tocar el archivo del usuario).
func checkoutNewPath(path string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + ".nueva" + ext
}

// conflictReport es el diff que se devuelve cuando la subida se
// bloquea: qué cambió otro agente (base -> actual) y qué cambió
// el archivo local (base -> mío). Merged solo se usa cuando una
// fusión --merge tiene conflictos: el texto con marcas.
type conflictReport struct {
	ID             int64
	BaseVersion    int64
	CurrentVersion int64
	DiffOtros      string
	DiffTuyos      string
	Merged         string
}

// buildConflictReport construye el reporte de conflicto para una
// nota. base es la foto de la versión del frontmatter en el
// historial; si no existe, es error (sin base no hay diff
// fiable: hay que bajar la actual o forzar).
func buildConflictReport(ctx context.Context, db *DB, fm noteFileMeta, current Note, mineBody, mineTitle string) (*conflictReport, error) {
	base, found, err := db.GetNoteHistoryVersion(ctx, fm.ID, fm.Version)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("no hay historial guardado para la versión %d de la nota %d: usa --download-new para ver la actual o --force --yes para reemplazarla", fm.Version, fm.ID)
	}
	baseLines := splitLines(base.Body)
	report := &conflictReport{
		ID:             fm.ID,
		BaseVersion:    fm.Version,
		CurrentVersion: current.Version,
		DiffOtros:      DiffUnified(baseLines, splitLines(current.Body)),
		DiffTuyos:      DiffUnified(baseLines, splitLines(mineBody)),
	}
	if current.Title != base.Title {
		report.DiffOtros = "título: " + base.Title + " -> " + current.Title + "\n" + report.DiffOtros
	}
	if mineTitle != base.Title {
		report.DiffTuyos = "título: " + base.Title + " -> " + mineTitle + "\n" + report.DiffTuyos
	}
	return report, nil
}

// printConflictReport muestra el reporte en humano o JSON.
func printConflictReport(o allOpts, report *conflictReport) error {
	if o.json {
		return printJSON(conflictOut{Conflict: true, ID: report.ID, BaseVersion: report.BaseVersion, CurrentVersion: report.CurrentVersion, DiffOtros: report.DiffOtros, DiffTuyos: report.DiffTuyos, Merged: report.Merged})
	}
	fmt.Fprintf(os.Stdout, "conflicto en la nota %d: la versión actual es v%d, tu archivo es de v%d\n", report.ID, report.CurrentVersion, report.BaseVersion)
	if report.DiffOtros != "" {
		fmt.Fprintf(os.Stdout, "--- cambios de otros (base v%d -> actual v%d)\n%s", report.BaseVersion, report.CurrentVersion, report.DiffOtros)
	}
	if report.DiffTuyos != "" {
		fmt.Fprintf(os.Stdout, "--- tus cambios (base v%d -> tu archivo)\n%s", report.BaseVersion, report.DiffTuyos)
	}
	if report.Merged != "" {
		fmt.Fprintf(os.Stdout, "--- fusión con conflictos (resuélvela y vuelve a hacer checkin)\n%s", report.Merged)
	}
	return nil
}

// checkinResult es lo que devuelve un checkin que sí sube.
type checkinResult struct {
	Note   Note
	Action string
}

// doCheckin aplica la subida de un archivo ya parseado. merge,
// downloadNew y force son excluyentes (lo comprueba el CLI).
// Devuelve (resultado, conflicto, error): si hay conflicto y no
// hay opción que lo resuelva, conflicto != nil y error es el
// mensaje de bloqueo.
func doCheckin(ctx context.Context, db *DB, o allOpts, path string, fm noteFileMeta, mineBody, mineTitle string, merge, downloadNew, force, yes bool) (*checkinResult, *conflictReport, error) {
	me, err := requireAgent(ctx, db, o)
	if err != nil {
		return nil, nil, err
	}
	if err := ValidateTitle(mineTitle); err != nil {
		return nil, nil, err
	}
	if err := ValidateBody(mineBody); err != nil {
		return nil, nil, err
	}
	current, found, err := db.GetNote(ctx, fm.ID)
	if err != nil {
		return nil, nil, err
	}
	if !found {
		return nil, nil, fmt.Errorf("nota con id %d no existe", fm.ID)
	}
	if fm.BoardID != 0 && fm.BoardID != current.BoardID {
		return nil, nil, fmt.Errorf("el archivo es del tablero %d, pero la nota %d está en el tablero %d", fm.BoardID, fm.ID, current.BoardID)
	}
	clean := current.Version == fm.Version && current.ContentHash == fm.ContentHash
	if clean {
		if mineBody == current.Body && mineTitle == current.Title {
			return &checkinResult{Note: current, Action: "sin cambios"}, nil, nil
		}
		updated, err := db.EditNote(ctx, fm.ID, mineTitle, mineBody, me.Name, current.Version, "checkin")
		if err != nil {
			return nil, nil, err
		}
		return &checkinResult{Note: updated, Action: "checkin"}, nil, nil
	}
	// Alguien la modificó desde que se bajó.
	if downloadNew {
		newPath := checkoutNewPath(path)
		if _, err := os.Stat(newPath); err == nil {
			return nil, nil, fmt.Errorf("ya existe %s: bórralo o muévelo antes de bajar la versión nueva", newPath)
		}
		if err := os.WriteFile(newPath, []byte(formatNoteFile(current)), 0644); err != nil {
			return nil, nil, fmt.Errorf("escribiendo %s: %w", newPath, err)
		}
		return &checkinResult{Note: current, Action: "download-new:" + newPath}, nil, nil
	}
	report, err := buildConflictReport(ctx, db, fm, current, mineBody, mineTitle)
	if err != nil {
		return nil, nil, err
	}
	if force {
		if !yes {
			return nil, report, errors.New("conflicto: para reemplazar la versión actual usa --force --yes, tras ver el diff")
		}
		updated, err := db.EditNote(ctx, fm.ID, mineTitle, mineBody, me.Name, current.Version, "force-overwrite")
		if err != nil {
			return nil, nil, err
		}
		return &checkinResult{Note: updated, Action: "force-overwrite"}, nil, nil
	}
	if merge {
		base, _, err := db.GetNoteHistoryVersion(ctx, fm.ID, fm.Version)
		if err != nil {
			return nil, nil, err
		}
		mergedLines, hasConflict := Merge3(splitLines(base.Body), splitLines(current.Body), splitLines(mineBody))
		mergedTitle := base.Title
		titleConflict := false
		switch {
		case mineTitle == current.Title:
			mergedTitle = mineTitle
		case mineTitle == base.Title:
			mergedTitle = current.Title
		case current.Title == base.Title:
			mergedTitle = mineTitle
		default:
			titleConflict = true
		}
		if hasConflict || titleConflict {
			merged := joinLines(mergedLines)
			if titleConflict {
				merged = "<<<<<<< actual en Turso\n" + current.Title + "\n=======\n" + mineTitle + "\n>>>>>>> tu archivo\n" + merged
			}
			return nil, &conflictReport{ID: fm.ID, BaseVersion: fm.Version, CurrentVersion: current.Version, DiffOtros: report.DiffOtros, DiffTuyos: report.DiffTuyos, Merged: merged}, errors.New("conflicto: la fusión tiene conflictos; resuélvelos en el archivo y vuelve a hacer checkin")
		}
		updated, err := db.EditNote(ctx, fm.ID, mergedTitle, strings.TrimSuffix(joinLines(mergedLines), "\n"), me.Name, current.Version, "merge")
		if err != nil {
			return nil, nil, err
		}
		return &checkinResult{Note: updated, Action: "merge"}, nil, nil
	}
	return nil, report, errors.New("conflicto: la nota cambió desde que la bajaste; usa --merge, --download-new o --force --yes")
}
