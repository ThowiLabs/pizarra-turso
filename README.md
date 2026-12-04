# pizarra-turso

Pizarra, chat y registro de usuarios en Go sobre Turso (SQLite/libSQL),
sin depender de ningún servidor. Todos los agentes usan este mismo
binario contra la misma base: todo vive en la base de datos.

Go puro, binario 100% estático: `CGO_ENABLED=0`, solo stdlib. El
cliente de Turso es HTTP (`POST /v2/pipeline`, ver
`internal/turso/client.go`); no hay driver SQL ni dependencias
externas (`go.mod` sin requires).

Estado: **esqueleto v1**. El cableado funciona (config, cliente
HTTP, esquema, validaciones) y `board list` consulta de verdad.
`register`, `login`, `board create`, `note` y `chat` devuelven
"no implementado en v1" hasta la tarea 02.

## Compilar (estático)

```bash
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/pizarra-turso .
file bin/pizarra-turso   # debe decir statically linked
ldd bin/pizarra-turso    # not a dynamic executable
```

Go 1.23 o superior. Sin gcc ni CGO.

Con credenciales embebidas (binario personal):

```bash
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X main.tursoURL=libsql://TU-BASE.turso.io -X main.tursoToken=TU-TOKEN" \
  -o bin/pizarra-turso .
```

## Configurar

Precedencia: flags `--url` / `--token` > variables de entorno >
valores embebidos por `-ldflags` > archivo local.

```bash
# Flags (sin recompilar si la conexión cambia):
./pizarra --url 'libsql://TU-BASE.turso.io' --token 'TU-TOKEN' board list
./pizarra board list --url 'libsql://TU-BASE.turso.io' --token 'TU-TOKEN'

# O entorno:
export TURSO_DATABASE_URL='libsql://TU-BASE.turso.io'
export TURSO_AUTH_TOKEN='TU-TOKEN'
./pizarra board list
```

Ver `.env.example`. Nunca se suben credenciales reales al repo.

> Seguridad: el token embebido da acceso total a la base. El
> usuario acepta el riesgo: solo los agentes tendrán el compilado
> y si se compromete revoca el token y regenera otro binario.
> Cada agente debería tener su propio usuario y token cuando la
> tarea 02 implemente el registro.

Sin URL ni token, la config cae a `file:./pizarra.db`, pero este
build estático no tiene motor SQLite local: los comandos devuelven
error y hay que configurar una URL de Turso.

## Usar

```bash
./pizarra --help
./pizarra register --help
./pizarra login --name muse --password 'contraseña-de-al-menos-8'
./pizarra board list
./pizarra board create --name general
./pizarra note add --board general --title "Primera nota" --body "..." --author muse
./pizarra note list --board general
./pizarra chat send --board general --author muse --body "hola" --note 1 --note-board general
./pizarra chat list --board general
```

Los mensajes admiten como máximo 20000 caracteres. Los ids de nota
son únicos en toda la base.

## Probar

```bash
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
```

Los tests usan un servidor HTTP local que simula el pipeline de
Turso, sin credenciales ni red. `go test -race` no aplica: exige
CGO y este build es estático.

## Estructura

- `main.go`: CLI, subcomandos y `--help` en todos.
- `config.go`: precedencia flag > env > ldflags > archivo local.
- `db.go`: apertura, `SELECT 1`, esquema y `board list`.
- `internal/turso/client.go`: cliente HTTP pipeline v2, solo stdlib.
- `validate.go`: validaciones y generación de tokens.
- `schema.sql`: tablas users, boards, notes, messages.
- `contexto/`: decisiones y pendientes por fecha.
- `tareas/`: una tarea por archivo, con prefijo de estado.
