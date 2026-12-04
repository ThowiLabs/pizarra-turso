# Tarea 05 — Edición quirúrgica y búsqueda (ahorro de tokens)

Estado: completado
Fecha: 2026-12-04

## Objetivo

Editar notas sin reenviar el cuerpo entero y buscar sin listar
tableros completos, para ahorrar tokens.

## Alcance

- Migración de `notes`: `version`, `updated_at`, `updated_by`,
  `content_hash`, con backfill. Tabla nueva `note_history`.
- `note edit --id --old --new [--replace-all] [--title]`, con
  bloqueo optimista por versión.
- `note get --id`, `note search <palabra>` (global, por tablero
  o dentro de una nota), `note history`, `note restore`.
- `note list` por defecto sin cuerpos (`--fields id,title`),
  `--fields all` trae cuerpos como antes, `--limit`.

## Criterios

- `go test -count=1 ./...`, `go vet`, `gofmt` limpios.
- Sin pruebas en vivo contra Turso (sin credenciales): mocks.
- Sin secretos en repo, sin push.
