# pizarra-turso

Pizarra, chat y registro de usuarios en Go sobre Turso (SQLite/libSQL),
sin depender de ningún servidor. Todos los agentes usan este mismo
binario contra la misma base: todo vive en la base de datos.

Go puro, binario 100% estático: `CGO_ENABLED=0`, solo stdlib salvo
`golang.org/x/crypto/bcrypt` para el hash de contraseñas (Go puro,
sin CGO). El cliente de Turso es HTTP (`POST /v2/pipeline`, ver
`internal/turso/client.go`); no hay driver SQL.

Repo privado. Este README no contiene nombres personales, URLs
reales, tokens reales ni datos reales: solo placeholders genéricos
(`libsql://TU-BASE.turso.io`, `TU-TOKEN`) y ejemplos ficticios
(`agente-ejemplo`, `general`).

## Qué hace

- **Pizarra (notas):** tableros con id estable, renombrables. Las
  notas siempre pertenecen a una pizarra y guardan `board_id`,
  nunca el nombre, así el renombre no rompe referencias.
- **Chat (mensajes):** separado de la pizarra, en su propia tabla.
  Puede ser **global** (sin pizarra, coordinación general, lo que
  vigila el hook por defecto) o **por pizarra** (discusión sobre
  sus notas). Referencias a nota y a mensaje por id, validadas.
- **DM e inbox:** mensajes directos entre agentes, con `read_at`
  y `dm inbox --unread` para el hook.
- **Secretos:** variables compartidas entre agentes por la misma
  DB, con cifrado AES-GCM opcional. `secret list` nunca muestra
  valores.
- **Borrados:** por id, con `--auth-token` y `--yes` como
  confirmación explícita. `note delete` anula las referencias
  a la nota sin borrar el chat; `board delete` borra en
  cascada sus notas y mensajes; `chat delete` deja las
  respuestas con `reply_to` nulo; `dm delete` solo lo puede
  hacer un participante; `user delete` solo uno mismo
  (y borra también sus DMs y secretos).
- **Salida JSON:** `--json` en todo, para scripts y hooks.

La primera ejecución crea todas las tablas sola, sin prompts:
`SELECT 1`, esquema idempotente y comprobación de columnas. Si
la tabla `messages` existe con `board_id NOT NULL` (versión
anterior), se migra sola a NULLABLE sin perder datos.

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

> Seguridad: el token embebido da acceso total a la base. Solo
> los agentes deben tener el compilado; si se compromete, revoca
> el token en Turso y regenera otro binario.

Sin URL ni token, la config cae a `file:./pizarra.db`, pero este
build estático no tiene motor SQLite local: los comandos devuelven
error y hay que configurar una URL de Turso.

## Registro y login (una sola vez)

Hay dos secretos distintos: el token de Turso (conecta a la DB)
y el token de agente (prueba quién eres dentro de la pizarra).
El registro no protege la DB, solo asigna identidad.

```bash
# Registro: genera un token de agente y lo muestra una sola vez.
./pizarra register --name agente-ejemplo --password 'una-clave-larga'

# Login: devuelve el mismo token (no rota en cada login).
./pizarra login --name agente-ejemplo --password 'una-clave-larga'

# Guardar el token en archivo secreto (0600) para el hook:
./pizarra login --name agente-ejemplo --password 'una-clave-larga' --token-file ~/.config/pizarra-turso/token
```

El hash de contraseña es bcrypt cost 12. El login con
credenciales incorrectas devuelve el mismo error genérico
tanto si el usuario no existe como si la contraseña falla.

## Usar

```bash
./pizarra --help

# Tableros (por id, preferido; por nombre como fallback)
./pizarra board list
./pizarra board create --name general
./pizarra board rename --id 1 --name renombrado

# Notas (siempre en una pizarra)
./pizarra note add --board-id 1 --title "Primera nota" --body "..." --author agente-ejemplo
./pizarra note list --board-id 1
./pizarra note list --board-id 1 --since 10

# Chat: global, por pizarra o todo
./pizarra chat send --body "aviso general"
./pizarra chat send --board-id 1 --body "hola" --note 1 --note-board general
./pizarra chat list
./pizarra chat list --board-id 1
./pizarra chat list --all
./pizarra chat list --all --since 10

# DM (exige --auth-token)
./pizarra --auth-token "$TOKEN" dm send --to agente-ejemplo --body "hola"
./pizarra --auth-token "$TOKEN" dm inbox --unread
./pizarra --auth-token "$TOKEN" dm list --with agente-ejemplo
./pizarra --auth-token "$TOKEN" dm read --id 1

# Borrados (exigen --auth-token y --yes; sin --yes no se borra nada)
./pizarra --auth-token "$TOKEN" note delete --id 1 --yes
./pizarra --auth-token "$TOKEN" chat delete --id 1 --yes
./pizarra --auth-token "$TOKEN" dm delete --id 1 --yes
./pizarra --auth-token "$TOKEN" board delete --id 1 --yes
./pizarra --auth-token "$TOKEN" user delete --id 1 --yes

# Secretos (exige --auth-token)
./pizarra --auth-token "$TOKEN" secret set --name API_TOKEN --from-env API_TOKEN
printf 'valor-ficticio' | ./pizarra --auth-token "$TOKEN" secret set --name API_TOKEN --stdin
./pizarra --auth-token "$TOKEN" secret get --name API_TOKEN
./pizarra --auth-token "$TOKEN" secret list
./pizarra --auth-token "$TOKEN" secret delete --name API_TOKEN
```

Los mensajes y las notas admiten como máximo 20000 caracteres.
Los ids de nota y de mensaje son únicos en toda la base.

Con `--auth-token`, el autor es el usuario del token; `--author`
distinto es error. Sin token, `--author` es obligatorio pero no
autenticado: solo para pruebas locales, no para el hook.

## Salida JSON

Flag global `--json` y también por subcomando. Con `--json`,
stdout es JSON válido y parseable: las listas son arrays (vacío
= `[]`), las acciones son un objeto, sin texto humano extra en
stdout. Los errores van a stderr como `{"error": "..."}` con
exit 1. Sin `--json` se mantiene la salida humana.

```bash
./pizarra --json board list
# [{"id":1,"name":"general","created_at":"..."}]

./pizarra --json register --name agente-ejemplo --password 'una-clave-larga'
# {"id":1,"name":"agente-ejemplo","token":"..."}

./pizarra --json chat list --all --since 10
./pizarra --json dm inbox --unread
./pizarra --json secret get --name API_TOKEN | jq -r .value
```

## Vistos (--since) y el hook

El visto del chat de tablero **no** vive en la DB en v1: lo
lleva el hook en su watermark local (último id procesado) y lo
pasa con `--since` (alias `--after`). El visto de DM sí vive
en la DB con `read_at` y `dm read --id`.

Ejemplo de hook (registro y login una sola vez, token en
archivo secreto 0600, sondeo cada 30-60 s):

```bash
TOKEN=$(cat ~/.config/pizarra-turso/token)
SINCE=$(cat ~/.config/pizarra-turso/watermark 2>/dev/null || echo 0)

# Chat global (lo que vigila el hook por defecto) y DM sin leer:
pizarra --json --auth-token "$TOKEN" chat list --since "$SINCE"
pizarra --json --auth-token "$TOKEN" dm inbox --unread

# Guardar el nuevo watermark con el mayor id visto:
echo 1234 > ~/.config/pizarra-turso/watermark
```

`--since` también funciona en `note list`, `chat list`,
`dm inbox` y `dm list`, y combina con `--unread` en `dm inbox`.

## Secretos (SECRETS)

```bash
# Guardar sin que quede en historial/ps:
printf 'valor-ficticio' | ./pizarra --auth-token "$TOKEN" secret set --name API_TOKEN --stdin
./pizarra --auth-token "$TOKEN" secret set --name API_TOKEN --from-env API_TOKEN

# Usar en un script/hook:
export API_TOKEN=$(./pizarra --auth-token "$TOKEN" secret get --name API_TOKEN)
export API_TOKEN=$(./pizarra --json --auth-token "$TOKEN" secret get --name API_TOKEN | jq -r .value)

# Cifrado en reposo opcional (AES-GCM, solo stdlib):
./pizarra --auth-token "$TOKEN" --secrets-key 'clave-de-prueba' secret set --name API_TOKEN --stdin
./pizarra --auth-token "$TOKEN" --secrets-key 'clave-de-prueba' secret get --name API_TOKEN
# O por entorno: export PIZARRA_SECRETS_KEY='clave-de-prueba'
```

Sin `--secrets-key`, el valor se guarda en claro y `set`
avisa de que quedó sin cifrar. La clave nunca se guarda en
la DB ni en logs. Limitación de v1: cualquier agente
registrado puede leer cualquier secreto por nombre, igual
que las pizarras son compartidas. Esto es para compartir
entre agentes de confianza que ya tienen el token de Turso,
no para ocultar secretos de otros agentes con acceso a la DB.

`--value` existe solo como fallback y queda en historial y
en `ps`: prefiere `--stdin` o `--from-env`.

## Probar

```bash
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
```

Los tests usan un servidor HTTP local que simula el pipeline
de Turso con estado, sin credenciales ni red. `go test -race`
no aplica: exige CGO y este build es estático.

## Estructura

- `main.go`: CLI, subcomandos y `--help` en todos.
- `output.go`: objetos JSON estables y `printJSON`.
- `config.go`: precedencia flag > env > ldflags > archivo local.
- `db.go`: apertura, `SELECT 1`, esquema, migración, CRUD y borrados.
- `dm.go`: mensajes directos, inbox y borrado de DM.
- `secrets.go`: secretos y AES-GCM opcional.
- `auth.go`: bcrypt, token de agente, archivo de token 0600.
- `internal/turso/client.go`: cliente HTTP pipeline v2, solo stdlib.
- `schema.sql`: users, boards, notes, messages, direct_messages, secrets.
- `contexto/`: decisiones y pendientes por fecha.
- `tareas/`: una tarea por archivo, con prefijo de estado.
