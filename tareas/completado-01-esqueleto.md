# Tarea 01 — Esqueleto v1

Estado: completado 2026-12-04 (commits 8dee669 y c68bf51 en
`main`). El esqueleto quedó sustituido por la tarea 02, que
implementa todos los comandos de verdad.

## Alcance

- Proyecto en `~/workspace/pizarra-turso`, módulo Go `pizarra-turso`.
- Go puro, binario 100% estático (`CGO_ENABLED=0`), solo stdlib,
  sin dependencias externas (`go.mod` sin requires). Cliente HTTP
  mínimo en `internal/turso/` contra la API pipeline v2 de Turso.
  El driver go-libsql quedó descartado por requerir CGO.
- `schema.sql`: users, boards, notes, messages, índices básicos.
- CLI con `register`, `login`, `board list/create`, `note add/list`,
  `chat send/list`, con `--help` en todos. `board list` consulta
  de verdad; el resto devuelve "no implementado en v1".
- Config por precedencia: flags `--url`/`--token` > env
  `TURSO_DATABASE_URL` / `TURSO_AUTH_TOKEN` > valores embebidos
  por `-ldflags -X main.tursoURL=... -X main.tursoToken=...` >
  archivo local `file:./pizarra.db` (el modo local no tiene motor
  en el build estático; los comandos exigen Turso).
- `README.md` para uso por agentes, `.env.example`, `.gitignore`
  (cubre `/bin/` y el binario).
- `contexto/001-inicio.md` y `contexto/002-build-estatico-http.md`.
- Tests con servidor HTTP local que simula el pipeline
  (`go test ./...` en verde, sin credenciales ni red).
- Prueba en vivo contra la base real y binario de prueba en
  `bin/pizarra-turso` con credenciales embebidas (fuera de git,
  no se commitea). Ver `contexto/002-build-estatico-http.md`.

## Verificación

```bash
export PATH="$HOME/.local/go/bin:$PATH"
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/pizarra-turso .
file bin/pizarra-turso
ldd bin/pizarra-turso
./bin/pizarra-turso --help
./bin/pizarra-turso board list
```

## Commit

```text
Summary:
Reescribir pizarra-turso a Go puro estático con cliente HTTP de Turso

Description:
Elimina el driver go-libsql por requerir CGO; cliente mínimo
stdlib contra /v2/pipeline, flags --url/--token, board list real
y tests con mock HTTP del pipeline.
```
