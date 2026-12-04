# Tarea 01 — Esqueleto v1

Estado: trabajo hecho en el árbol de trabajo, pendiente de revisión
y commit en `main` (el commit lo hace el coordinador).

## Alcance

- Proyecto en `~/workspace/pizarra-turso`, módulo Go `pizarra-turso`.
- `go.mod` con el driver `github.com/tursodatabase/go-libsql`.
- `schema.sql`: users, boards, notes, messages, índices básicos.
- CLI con `register`, `login`, `board list/create`, `note add/list`,
  `chat send/list`, con `--help` en todos.
- Config por env `TURSO_DATABASE_URL` / `TURSO_AUTH_TOKEN`, fallback
  a archivo local `file:./pizarra.db`, y soporte de credenciales
  embebidas por `-ldflags -X main.tursoURL=... -X main.tursoToken=...`.
- `README.md` para uso por agentes, `.env.example`, `.gitignore`.
- `contexto/001-inicio.md`.
- Un test mínimo con base local (`go test ./...` en verde) y
  compilación verificada (`go build ./...`).

## Verificación

```bash
export PATH="$HOME/.local/go/bin:$PATH"
go test ./...
go vet ./...
gofmt -l .
go build -o pizarra .
./pizarra --help
./pizarra board --help
```

## Commit

```text
Summary:
Crear esqueleto v1 de pizarra-turso en Go sobre Turso

Description:
CLI sin servidor MCP con config por entorno o ldflags, esquema
SQL inicial (users, boards, notes, messages), validaciones y
tests con base libSQL local.
```
