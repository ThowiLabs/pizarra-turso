# pizarra-turso

Pizarra, chat y registro de usuarios en Go sobre Turso (SQLite/libSQL),
sin depender de ningún servidor. Todos los agentes usan este mismo
binario contra la misma base: todo vive en la base de datos.

Estado: **esqueleto v1**. El cableado funciona (config, apertura de
base, esquema, validaciones). Los subcomandos de datos devuelven
"no implementado en v1" hasta la tarea 02.

## Compilar

```bash
go build -o pizarra .
```

Go 1.23 o superior. El driver `github.com/tursodatabase/go-libsql`
usa CGO: hace falta un compilador C (gcc) en el equipo de compilación.

## Configurar

En orden de precedencia:

1. Valores embebidos en compilación (binario personal):

```bash
go build -ldflags "-X main.tursoURL=libsql://TU-BASE.turso.io -X main.tursoToken=TU-TOKEN" -o pizarra .
```

2. Variables de entorno:

```bash
export TURSO_DATABASE_URL='libsql://TU-BASE.turso.io'
export TURSO_AUTH_TOKEN='TU-TOKEN'
./pizarra board list
```

3. Sin nada: archivo local `file:./pizarra.db`, para tests y desarrollo.

Ver `.env.example`. Nunca se suben credenciales reales al repo.

> Seguridad: embeber el token en el binario da acceso total a la base.
> Solo vale para un binario personal, nunca para compartirlo ni
> publicarlo. Cada agente debería tener su propio usuario y token
> (ver `tareas/pendiente-02-auth-y-crud.md`).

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
go test ./...
go vet ./...
gofmt -l .
```

Los tests usan una base libSQL en archivo temporal, sin credenciales
de Turso ni red.

## Estructura

- `main.go`: CLI, subcomandos y `--help` en todos.
- `config.go`: precedencia ldflags > env > archivo local.
- `db.go`: apertura de base y aplicación de `schema.sql`.
- `validate.go`: validaciones y generación de tokens.
- `schema.sql`: tablas users, boards, notes, messages.
- `contexto/`: decisiones y pendientes por fecha.
- `tareas/`: una tarea por archivo, con prefijo de estado.
