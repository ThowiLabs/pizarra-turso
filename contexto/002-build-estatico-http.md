# Fecha

2026-12-04

# Objetivo

Corrección sobre el esqueleto v1 (contexto/001-inicio.md): Go puro,
100% estático, sin CGO y sin el driver go-libsql. Cliente HTTP
mínimo contra la API de Turso (pipeline v2) con solo stdlib, y
prueba en vivo contra la base real del usuario con credenciales
embebidas por ldflags en un binario de prueba.

# Decisiones tomadas

- Se elimina `github.com/tursodatabase/go-libsql` (requería CGO y
  no daba binario estático). `go.mod` queda sin requires; `go.sum`
  se borra. Justificación: Turso expone SQL por HTTP y el
  protocolo es JSON simple; un cliente de ~200 líneas con
  net/http + encoding/json basta y no arrastra dependencias.
- Protocolo verificado en docs.turso.tech (SQL over HTTP
  Reference): `POST {base}/v2/pipeline`, header
  `Authorization: Bearer <token>`, body
  `{"requests":[{"type":"execute","stmt":{"sql":...,"args":[...]}},
  {"type":"close"}]}`. Conversión `libsql://HOST` a
  `https://HOST/v2/pipeline`. Args con valores como strings JSON
  (`{"type":"integer","value":"1"}`); tipos null, integer, float,
  text, blob. Respuesta con `results[0]` ok/error, `cols`, `rows`
  (celdas `{"type","value"}`), `affected_row_count` y
  `last_insert_rowid`.
- Cliente en `internal/turso/`: `New`, `PipelineURL`, `Execute` /
  `Query`, tipos `Arg`, `Value`, `Result`. Cada Execute es una
  llamada HTTP propia con su `close`: sin baton ni sesiones entre
  llamadas. Timeout HTTP de 15 s. Sin transacciones multi-llamada
  en v1.
- Config: precedencia flag `--url`/`--token` > env
  (`TURSO_DATABASE_URL`, `TURSO_AUTH_TOKEN`) > ldflags
  (`-X main.tursoURL`, `-X main.tursoToken`) > archivo local
  `file:./pizarra.db`. Los flags existen a nivel global
  (`pizarra --url ... board list`) y por subcomando.
- El usuario acepta el riesgo del token embebido: solo los agentes
  tendrán el compilado; si se compromete, revoca el token y
  regenera otro binario. El README lo documenta.
- Modo local: sin motor SQLite en el build estático, `file:` ya no
  abre base local; `OpenDB` devuelve error claro y pide URL de
  Turso. La config sigue cayendo a `file:./pizarra.db` como valor
  por defecto, pero los comandos exigen Turso.
- `board list` se implementa de verdad (SELECT a boards) para que
  la prueba en vivo sea una consulta real. El resto de subcomandos
  sigue como stub hasta la tarea 02.
- Build verificado: `CGO_ENABLED=0 go build -trimpath -ldflags
  "-s -w"`, con `file` y `ldd` mostrando estático.

# Arquitectura actual

Un solo paquete `main` + `internal/turso`:

- `main.go`: CLI, flags globales y por comando.
- `config.go`: precedencia de conexión.
- `db.go`: `OpenDB` (SELECT 1 + esquema), `ApplySchema`, `ListBoards`.
- `internal/turso/client.go`: cliente pipeline v2.
- `validate.go`, `schema.sql`: sin cambios de fondo.

# Librerías usadas

- Ninguna externa. Solo stdlib de Go 1.23.

# Archivos importantes modificados

- `go.mod`, `go.sum` (borrado): sin dependencias.
- `internal/turso/client.go`, `internal/turso/client_test.go`: nuevos.
- `config.go`, `db.go`, `main.go`, `main_test.go`: reescritos a HTTP.
- `README.md`, `.gitignore` (añade `/bin/`): actualizados.
- `bin/pizarra-turso`: binario de prueba con credenciales
  embebidas, fuera de git, no se versiona ni se comparte.

# Problemas encontrados

- `PipelineURL` duplicaba `/v2/pipeline` si la URL ya lo traía.
  Solución: solo se añade si el path no termina en `/v2/pipeline`.
  Test de regresión en `TestPipelineURL`.
- El FlagSet global devolvía `flag.ErrHelp` con `--help` y el test
  lo tomaba como error. Solución: en `run()` se traduce ErrHelp a
  uso impreso y salida correcta.
- `go test -race` exige CGO y no corre con `CGO_ENABLED=0`.
  No aplica al build estático; el código no usa goroutines ni
  estado mutable compartido.

# Soluciones implementadas

- Reescritura a estático + cliente HTTP, tests en verde con
  servidor HTTP local que simula el pipeline.
- Prueba en vivo contra la base real (ver Estado de tests):
  conexión, creación del esquema y `board list` con el binario
  de prueba embebido.

# Estado de tests

- `CGO_ENABLED=0 go test ./...`: en verde (paquetes `main` e
  `internal/turso`: validaciones, config, pipeline, mock de Turso
  y `board list` contra mock).
- `CGO_ENABLED=0 go vet ./...`, `gofmt -l .`: limpios.
- Prueba en vivo contra la base real del usuario, con credenciales
  usadas solo en memoria (entorno del proceso) y embebidas por
  ldflags en el binario de prueba `bin/pizarra-turso` (fuera de
  git): conexión OK (SELECT 1), esquema creado OK (tablas users,
  boards, notes, messages), `board list` real OK y vacío
  ("sin tableros"). Verificado por tres vías: env, flags
  `--url`/`--token` y valores embebidos sin env ni flags.
  Hallazgo: en esta VM la salida a internet pasa por proxy con CA
  propia; correr el binario con `env -i` falla el TLS por falta
  de ese entorno, no por las credenciales. Con el entorno normal
  funciona.

# Estado de seguridad

- Sin secretos reales en el repo: ni en código, ni `.env`,
  ni `contexto/`, ni `tareas/`, ni README, ni logs. Las
  credenciales de la prueba en vivo se usaron solo en memoria
  (variables de entorno del proceso) y en el binario de prueba
  `bin/pizarra-turso`, que está en `.gitignore` y no se commitea.
- El token nunca se imprime: el cliente no lo registra y los
  errores HTTP truncan el cuerpo sin incluir headers.
- Riesgo aceptado por el usuario (ver Decisiones): token embebido
  en binario solo para agentes; revocable y regenerable.
- Pendiente (tarea 02): hash de contraseñas, comparación de
  tokens en tiempo constante, autorización por tablero.

# Pendientes

- Tarea 02: auth y CRUD reales sobre el cliente HTTP
  (register con hash, login, board create, note, chat).
- Búsqueda de notas/mensajes: LIKE en v2 o FTS5 si hace falta.
- Decidir si `author` pasa a FK a users.
- Rotación: si el token embebido se compromete, revocar en Turso
  y regenerar `bin/pizarra-turso` con el token nuevo.

# Próximos pasos

1. Implementar tarea 02 y probar register/login/note/chat contra
   la base real.
2. Commit de la reescritura estática en `main` como ThowiLabs.
