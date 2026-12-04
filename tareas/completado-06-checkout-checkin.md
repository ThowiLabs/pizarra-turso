# Tarea 06 — Bajar, editar y subir notas como .md (flujo tipo GitHub)

Estado: completado
Fecha: 2026-12-04

## Objetivo

Editar una nota en un archivo .md local y subirla con control
de conflictos: si alguien la modificó, la subida se bloquea y
devuelve el diff; se puede fusionar, bajar la versión nueva o
reemplazarla solo con confirmación explícita.

## Alcance

- diff.go: DiffLines y Merge3 por líneas (stdlib, LCS).
- Formato .md con frontmatter (id, board_id, version,
  content_hash, title, author, updated_at) + cuerpo.
- `note checkout --id --out`, `note checkin <archivo>`
  [--merge] [--download-new] [--force --yes],
  `note diff --id --file`, `note status --id --file`.

## Criterios

- `go test -count=1 ./...`, `go vet`, `gofmt` limpios.
- Sin pruebas en vivo contra Turso (sin credenciales): mocks.
- Sin secretos en repo, sin push.
