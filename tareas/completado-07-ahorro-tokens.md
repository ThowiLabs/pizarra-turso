# Tarea 07 — Ahorro de tokens en el resto (chat, DM, ayuda, skill, README)

Estado: completado
Fecha: 2026-12-04

## Objetivo

Cerrar el ahorro de tokens fuera de las notas: chat y DM con
límites, verificar que `board list` no trae cuerpos, y dejar
documentado todo lo nuevo (tareas 05–07) en `--help`, `skill`
y README.

## Alcance

- `chat list [--last <n>] [--limit <n>]` (`--last` trae solo
  los últimos n, devueltos en orden cronológico; `--since` y
  `--after` ya existían).
- `dm inbox [--unread] [--limit <n>]`,
  `dm list --with <id|nombre> [--limit <n>]`.
- Verificar y documentar que `board list` no trae cuerpos de
  notas.
- `--help` completo, `skill` (skill-pizarra.md) y README con
  los comandos nuevos, ejemplos y la advertencia de que
  `note list` sin `--fields all` ya no trae cuerpos, más el
  flujo checkout/checkin con ejemplo.

## Criterios

- `go test -count=1 ./...`, `go vet`, `gofmt` limpios.
- Sin pruebas en vivo contra Turso (sin credenciales): mocks.
- Sin secretos en repo, sin push.
