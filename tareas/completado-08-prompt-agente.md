# Tarea 08 — Prompt de agente en el binario y skill formato Claude Code

Estado: completado
Fecha: 2026-12-04

## Objetivo

Añadir el prompt genérico de conexión al binario
(`pizarra prompt`) y crear en el repo una skill en formato
Claude Code, en un solo archivo (`skills/pizarra-turso/
SKILL.md`), con `pizarra skill` generando ese mismo
contenido.

## Alcance

- `pizarra prompt [--out prompt-agente.md]`: prompt
  completo, compilado en el binario, solo placeholders.
- `skills/pizarra-turso/SKILL.md`: frontmatter YAML
  (name, description), 9 pasos resumidos, requisitos,
  seguridad, sección "Conectar un agente nuevo".
- `pizarra skill` genera exactamente ese mismo contenido
  (misma constante, test de igualdad con el repo).
- `--help` lista `prompt`; README con una fila y una línea.

## Criterios

- `go test -count=1 ./...`, `go vet`, `gofmt` limpios.
- Sin pruebas en vivo contra Turso (sin credenciales): mocks.
- Sin secretos en repo: prompt y skill solo placeholders.
