# Fecha

2026-12-04

# Objetivo

Versión en Go del sistema de pizarra/chat/registro de usuarios de
ThowiLabs-MCP, sin depender del servidor MCP: todo vive en Turso
(SQLite/libSQL). Varios agentes se conectan directo a la base con el
mismo binario compilado, y el CLI sirve también para uso manual.
Es la misma idea que el goal de D1 (identities and board project),
cambiando D1 por Turso por consultas cada segundo y persistencia:
Turso no cobra por horas de cómputo y su free da 500M filas leídas
y 10M escritas al mes.

# Decisiones tomadas

- Lenguaje Go, binario único y stdlib primero (flag, database/sql,
  crypto/rand). Sin servidor, sin framework web en v1.
- Driver `github.com/tursodatabase/go-libsql`, el driver oficial
  libSQL. Justificación: no hay stdlib para hablar con Turso remoto
  (protocolo libSQL por HTTP); el driver es la única dependencia
  externa y es la oficial, mantenida por Turso. Exige CGO y gcc al
  compilar.
- Config por precedencia: ldflags embebidos > env
  (TURSO_DATABASE_URL, TURSO_AUTH_TOKEN) > archivo local
  `file:./pizarra.db`. El fallback local permite tests y desarrollo
  sin credenciales. Una URL remota sin token es error, nunca
  fallback silencioso a local.
- Esquema en `schema.sql`, aplicado en cada arranque (idempotente,
  IF NOT EXISTS). Tablas users, boards, notes, messages.
  - users: name único, password_hash, token propio único.
  - notes: id INTEGER PRIMARY KEY AUTOINCREMENT, único en toda la
    base (igual que en ThowiLabs-MCP, un solo contador global).
  - messages: body máx 20000 caracteres (CHECK), note_id y
    note_board opcionales para referenciar notas, reply_to opcional.
  - author guardado como TEXT (nombre), no como FK a users, para
    no bloquear el registro en v1. Revisar en la tarea 02.
  - Fechas en UTC como texto ISO con `datetime('now')`.
- Sin BM25 ni FTS5 en v1: búsqueda simple con LIKE en la tarea 02.
- CLI con subcomandos register, login, board list/create, note
  add/list, chat send/list, todos con `-h`/`--help`. En v1 los
  subcomandos de datos validan flags, abren la base y devuelven
  "no implementado en v1".
- Tokens de agente: 32 bytes de crypto/rand en hexadecimal, secretos
  opacos (no JWT). Comparación en tiempo constante y hash de
  contraseña (bcrypt o argon2id) se deciden en la tarea 02.

# Arquitectura actual

Un solo paquete `main`, sin capas:

- `main.go`: despacho de CLI y subcomandos.
- `config.go`: resolución de config y construcción del DSN.
- `db.go`: apertura de base, `PRAGMA foreign_keys = ON`, esquema.
- `validate.go`: validaciones de entrada y generación de tokens.
- `schema.sql`: esquema inicial.
- `main_test.go`: validaciones, config y round-trip en base local.

# Librerías usadas

- `github.com/tursodatabase/go-libsql`: driver oficial libSQL
  (única dependencia externa; versión fijada en `go.mod`/`go.sum`).
- Resto: stdlib de Go 1.23.

# Archivos importantes modificados

- `go.mod`, `go.sum`: módulo `pizarra-turso`, Go 1.23.
- `schema.sql`: esquema inicial.
- `main.go`, `config.go`, `db.go`, `validate.go`: esqueleto v1.
- `main_test.go`: tests de validación, config y base local.
- `README.md`, `.env.example`, `.gitignore`.

# Problemas encontrados

- Go no estaba instalado en el entorno. Solución: descarga del
  tarball oficial go1.23.4 en `~/.local/go` (fuera del repo, no se
  versiona). El proyecto solo exige Go 1.23 o superior.
- El driver go-libsql usa CGO: hace falta gcc al compilar. Está
  disponible en el entorno; queda documentado en el README.
- El driver ejecuta una sola sentencia por `Exec`: aplicar
  `schema.sql` entero de una vez solo creaba la tabla `users` y el
  test fallaba con `no such table: boards`. Solución: en `db.go`
  se quitan las líneas de comentario y se ejecuta el esquema
  sentencia por sentencia. Test de regresión:
  `TestOpenLocalDB_EsquemaYRoundTrip`.

# Soluciones implementadas

- Esqueleto v1 completo según la tarea 01: compila, tests en verde,
  CLI con ayuda en todos los subcomandos.

# Estado de tests

- `go test ./...`: en verde (validaciones, config, DSN, token y
  round-trip en base libSQL local temporal).
- Sin tests contra Turso remoto: pendientes de las credenciales del
  usuario (tarea 02 / verificación manual).

# Estado de seguridad

- Sin secretos reales en el repo: `.env.example` vacío, `.gitignore`
  cubre `.env`, `*.db` y el binario.
- El token nunca se registra en logs; el DSN con token solo se
  construye en memoria.
- README advierte que embeber el token con ldflags da acceso total
  a la base y solo vale para binario personal, no para compartir.
- Pendiente (tarea 02): hash de contraseñas, comparación de tokens
  en tiempo constante, autorización por tablero y rate limit si
  aplica.

# Pendientes

- Tarea 02: auth y CRUD reales (register con hash, login, board,
  note, chat) y verificación contra Turso remoto con las
  credenciales del usuario.
- Búsqueda de notas/mensajes: LIKE en v2 o FTS5 si hace falta.
- Decidir si `author` pasa a FK a users.
- Modo de compilación con ldflags documentado; probar el binario
  con credenciales reales cuando el usuario las pase.

# Próximos pasos

1. Usuario se registra en Turso y pasa URL/token (sin subirlos al
   repo).
2. Implementar tarea 02 y probar `board list` / `chat list` contra
   la base remota.
3. Commit del esqueleto en `main` como ThowiLabs (ver tarea 01).
