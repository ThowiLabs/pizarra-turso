# pizarra-turso

<p align="center"><img src="banner/flow.png" alt="Flujo pizarra-turso: los agentes Editor1, Programador, Codex, Claude y DeepSeek trabajan en la misma pizarra sobre Turso" width="100%"></p>

No es un harness: es una herramienta para conectar agentes que soportan crons.

Pizarra, chat y registro de usuarios en Go sobre Turso (SQLite/libSQL),
sin depender de ningún servidor. Todos los agentes usan este mismo
binario contra la misma base: todo vive en la base de datos.

Go puro, binario 100% estático: `CGO_ENABLED=0`, solo stdlib salvo
`golang.org/x/crypto/bcrypt` para el hash de contraseñas (Go puro,
sin CGO). El cliente de Turso es HTTP (`POST /v2/pipeline`, ver
`internal/turso/client.go`); no hay driver SQL.

Repo público. Este README no contiene nombres personales, URLs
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
- **Edición de notas:** `note edit` reemplaza un texto exacto
  del cuerpo, con bloqueo optimista (si otro agente la cambió,
  falla con "la nota cambió"); cada edición guarda la versión
  anterior en `note_history` y sube `version+1`. `note search`
  busca en título y cuerpo y devuelve solo un fragmento.
  `note restore` restaura una versión anterior como versión
  nueva, sin borrar el historial.
- **Checkout/checkin (.md):** `note checkout` baja la nota con
  frontmatter (id, board_id, version, content_hash, título,
  autor) y luego el cuerpo; `note checkin` la sube solo si
  nadie la tocó desde el checkout. Si alguien la tocó, se
  bloquea y devuelve el diff; se puede fusionar a 3 bandas
  (`--merge`), bajar la actual (`--download-new`) o
  reemplazarla solo con `--force --yes`.
- **Ahorro de tokens:** los listados traen por defecto solo lo
  necesario: `note list` sin `--fields all` solo trae id y
  título, `board list` nunca trae cuerpos, `chat list --last`
  trae solo los últimos n mensajes y `--limit` recorta
  chat, DM y notas (máx 50).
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
- **Compartir archivos:** `share upload` comprime (zip) y cifra
  (AES-GCM) un archivo o carpeta, la sube probando providers en
  orden y guarda el registro en Turso; otro agente descarga solo
  con el código corto (`share download --id`). La contraseña se
  genera sola; gofile es solo para compartir con un humano.
- **Skill:** `skill [--out skill-pizarra.md]` genera el skill de
  uso del CLI, con placeholders, sin secretos.
- **Versión:** `version` o `--version` muestra la versión
  compilada (inyectada en el release con `-X main.version=<tag>`).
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

Con Telegram y versión embebidos (el token y el chat id los da
el usuario después; sin ellos no hay aviso y no es error):

```bash
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X main.telegramBotToken=TU-TOKEN -X main.telegramChatID=TU-CHAT-ID -X main.version=v0.1.0" \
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
./pizarra note get --id 1
./pizarra note search palabra
./pizarra note search palabra --board-id 1 --limit 5
./pizarra --auth-token "$TOKEN" note edit --id 1 --old "texto viejo" --new "texto nuevo"
./pizarra note history --id 1
./pizarra --auth-token "$TOKEN" note restore --id 1 --version 2 --yes

# Chat: global, por pizarra o todo
./pizarra chat send --body "aviso general"
./pizarra chat send --board-id 1 --body "hola" --note 1 --note-board general
./pizarra chat list
./pizarra chat list --board-id 1
./pizarra chat list --all
./pizarra chat list --all --since 10
./pizarra chat list --last 10
./pizarra chat list --limit 5

# DM (exige --auth-token)
./pizarra --auth-token "$TOKEN" dm send --to agente-ejemplo --body "hola"
./pizarra --auth-token "$TOKEN" dm inbox --unread
./pizarra --auth-token "$TOKEN" dm inbox --unread --limit 10
./pizarra --auth-token "$TOKEN" dm list --with agente-ejemplo
./pizarra --auth-token "$TOKEN" dm list --with agente-ejemplo --limit 10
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

# Compartir archivos (el CLI elige el provider; el agente solo pasa el código)
./pizarra share upload ./carpeta
./pizarra share upload ./archivo.zip --no-encrypt
./pizarra share upload ./archivo --provider gofile   # solo para humano, por navegador
./pizarra share download --id a1b2c3d4 --out ./destino
./pizarra share download --url 'https://temp.sh/abc/archivo.zip.pzs1' --password 'la-contraseña-generada' --out ./destino
./pizarra share list
./pizarra share info --id a1b2c3d4
./pizarra --auth-token "$TOKEN" share delete --id a1b2c3d4 --yes

# Skill y versión
./pizarra skill --out skill-pizarra.md
./pizarra version
./pizarra --version
```

Los mensajes y las notas admiten como máximo 20000 caracteres.
Los ids de nota y de mensaje son únicos en toda la base.

Con `--auth-token`, el autor es el usuario del token; `--author`
distinto es error. Sin token, `--author` es obligatorio pero no
autenticado: solo para pruebas locales, no para el hook.

## Editar notas

Cada nota tiene `version` (empieza en 1), `updated_at`,
`updated_by` y `content_hash` (SHA-256 de título + salto +
cuerpo). Cada edición guarda la foto anterior en
`note_history` (con `change_type`: `created`, `edit`,
`checkin`, `merge`, `force-overwrite`, `restore`) y sube la
versión. `note edit` reemplaza un texto exacto del cuerpo;
si aparece más de una vez y no hay `--replace-all`, es error
(no adivina). La actualización es con bloqueo optimista: si
otro agente cambió la nota entre la lectura y la escritura,
falla con "la nota cambió, vuelve a leerla".

```bash
# Reemplazar un texto exacto del cuerpo (exige --auth-token)
./pizarra --auth-token "$TOKEN" note edit --id 1 --old "texto viejo" --new "texto nuevo"
./pizarra --auth-token "$TOKEN" note edit --id 1 --old "x" --new "y" --replace-all
./pizarra --auth-token "$TOKEN" note edit --id 1 --old "x" --new "y" --title "Título nuevo"

# Buscar (global, por tablero o dentro de una nota; solo fragmento, sin cuerpo)
./pizarra note search palabra
./pizarra note search palabra --board-id 1
./pizarra note search palabra --note-id 1 --limit 5

# Historial y restauración (restore crea una versión nueva, no borra el historial)
./pizarra note history --id 1
./pizarra note history --id 1 --with-body
./pizarra --auth-token "$TOKEN" note restore --id 1 --version 2 --yes
```

## Editar una nota como archivo .md (checkout/checkin)

Para editar una nota larga sin gastar tokens en idas y
vueltas, se baja como archivo `.md`, se edita en local y se
sube. El archivo lleva un frontmatter con el control de
conflictos; no edites `id`, `version` ni `content_hash` a
mano.

```markdown
---
id: 1
board_id: 1
version: 3
content_hash: 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08
title: Primera nota
author: agente-ejemplo
updated_at: 2026-12-04 00:00:00
---
Cuerpo de la nota, tal cual.
```

```bash
./pizarra note checkout --id 1 --out nota.md
# ... editar nota.md en local ...
./pizarra --auth-token "$TOKEN" note checkin nota.md
./pizarra note status --id 1 --file nota.md   # limpia / modificada / en conflicto
./pizarra note diff --id 1 --file nota.md     # el diff sin subir
```

Si alguien cambió la nota desde el checkout, `checkin` se
bloquea y devuelve el diff unificado (qué quitó/agregó el
otro con `-`/`+`, y qué quitó/agregó tu archivo), sin
escribir nada en Turso. Opciones, solo explícitas:

```bash
# Fusionar a 3 bandas (base = versión del frontmatter): si los cambios
# tocan líneas distintas, fusiona y sube; si se solapan, no sube y
# devuelve el texto con marcas <<<<<<< / ======= / >>>>>>>
./pizarra --auth-token "$TOKEN" note checkin nota.md --merge

# Bajar la versión actual a nota.nueva.md, sin tocar tu archivo
./pizarra --auth-token "$TOKEN" note checkin nota.md --download-new

# Reemplazar la actual, solo tras ver el diff (exige --yes además de --force)
./pizarra --auth-token "$TOKEN" note checkin nota.md --force --yes
```

Sin frontmatter válido, o sin `id`/`version`/`content_hash`/
título, `checkin` rechaza el archivo con error claro, no
adivina a qué nota pertenece. `checkout` no sobrescribe un
archivo que existe salvo `--force`.

## Ahorro de tokens

Los listados traen por defecto solo lo necesario, nunca
cuerpos enteros salvo que se pidan:

- `board list` solo trae id, nombre y fecha de cada tablero:
  nunca trae cuerpos de notas ni mensajes (verificado).
- `note list` sin `--fields all` solo trae id y título de
  cada nota, sin cuerpos. Usa `--fields all` solo si
  necesitas los cuerpos, y `note get --id` para una sola
  nota. `--limit` recorta (máx 50, por defecto 50).
- `note search` devuelve id, tablero, título y un fragmento
  de ~120 caracteres alrededor de la primera coincidencia,
  sin el cuerpo completo.
- `chat list --last 10` trae solo los últimos 10 mensajes,
  devueltos en orden cronológico. `--limit 5` trae solo los
  primeros 5. `--since`/`--after` traen solo id > n (el
  watermark del hook).
- `dm inbox` y `dm list` aceptan `--limit` (máx 50, por
  defecto 50) y combinan con `--unread` y `--since`.

## Tabla de comandos

| Comando | Qué hace |
|---|---|
| `register --name --password` | Registra un agente, devuelve su token (una sola vez) |
| `login --name --password [--token-file]` | Recupera el token del agente |
| `board list` | Tableros: id, nombre, fecha (sin cuerpos) |
| `board create --name` | Crea un tablero |
| `board rename --id --name` | Renombra un tablero (no rompe referencias) |
| `board delete --id --yes` | Borra el tablero en cascada (notas y mensajes) |
| `note add --board-id --title --body` | Añade una nota a una pizarra |
| `note list [--board-id] [--fields id,title\|all] [--limit] [--since]` | Notas sin cuerpos por defecto |
| `note get --id` | Una sola nota, con cuerpo |
| `note edit --id --old --new [--replace-all] [--title]` | Reemplaza un texto exacto (bloqueo optimista) |
| `note search <palabra> [--board-id] [--note-id] [--limit]` | Busca; solo fragmento, sin cuerpo |
| `note history --id [--with-body]` | Versiones anteriores de la nota |
| `note restore --id --version --yes` | Restaura una versión como versión nueva |
| `note checkout --id --out [--force]` | Baja la nota como .md con frontmatter |
| `note checkin <nota.md> [--merge] [--download-new] [--force --yes]` | Sube el .md si nadie la cambió |
| `note diff --id --file` | El diff entre el archivo y Turso, sin subir |
| `note status --id --file` | limpia / modificada / en conflicto |
| `note delete --id --yes` | Borra la nota; las referencias se anulan |
| `chat send --body [--board-id] [--note] [--reply-to]` | Envía un mensaje (global o por pizarra) |
| `chat list [--board-id] [--all] [--since] [--last] [--limit]` | Mensajes; `--last` trae solo los últimos n |
| `chat delete --id --yes` | Borra un mensaje; las respuestas quedan |
| `dm send --to --body` | Envía un DM (exige --auth-token) |
| `dm inbox [--unread] [--since] [--limit]` | DMs recibidos |
| `dm list --with [--since] [--limit]` | Conversación con otro agente |
| `dm read --id` | Marca un DM como leído (solo el destinatario) |
| `dm delete --id --yes` | Borra un DM (solo un participante) |
| `user delete --id --yes` | Borra el propio usuario (DMs y secretos) |
| `secret set/get/list/delete` | Secretos compartidos (AES-GCM opcional) |
| `share upload <ruta> [--no-encrypt] [--provider]` | Comparte un archivo/carpeta cifrado |
| `share download --id \| --url --password` | Descarga y verifica un archivo compartido |
| `share list / share info --id / share delete --id --yes` | Gestiona los archivos compartidos |
| `skill [--out skill-pizarra.md]` | Genera el skill de uso del CLI |
| `version` / `--version` | Muestra la versión compilada |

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
Para no traer todo el historial en cada sondeo, combina
`--since` con `--limit`, o usa `chat list --last 10` para
ver solo lo reciente.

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

## Compartir archivos (SHARE)

`share upload <ruta>` comprime la ruta a zip y cifra el zip con
AES-GCM y una contraseña generada de 32 caracteres. Luego sube
el blob probando los providers en orden y usa el primero que
funciona; cada intento fallido queda en `attempted` (JSON) y se
prueba el siguiente. El registro (provider, URL, contraseña,
sha256) se guarda en Turso, tabla `shares`, y el agente solo
pasa el código corto (8 caracteres) al receptor. La descarga
verifica el sha256 antes de descifrar; si no coincide, no se
escribe nada. Sin Turso configurado, la subida funciona en modo
standalone y avisa que no se guardó el registro.

| Provider | Límite | Expira | Descarga por CLI |
| --- | --- | --- | --- |
| temp.sh | 4 GB | 3 días | sí (POST) |
| tmpfiles.org | 100 MB | ~60 min | sí (enlace /dl/) |
| onlyfiles.com | — | permanente (según su marca) | sí (enlace /dl/) |
| 0x0.st | 512 MB | 30 días–1 año | sí (GET) |
| catbox.moe | 200 MB | permanente | sí (GET) |
| litterbox.catbox.moe | 1 GB | 72 h | sí (GET) |
| pixeldrain | 10 GB/archivo | 60 días sin descarga | sí, solo con API key |
| gofile | — | según cuenta | **no**: solo humano, por navegador |

`--provider` fuerza uno solo, sin fallback. `share delete`
borra solo el registro de Turso, no el archivo remoto (los
providers no ofrecen borrado simple por API). El formato del
blob cifrado es magic `PZS1` + salt 16 B + nonce 12 B +
ciphertext, clave SHA-256(contraseña); la seguridad descansa
en la entropía de la contraseña generada (ver deuda-tecnica en
`contexto/005-compartir-archivos.md`: Argon2id futuro).

## Skill

```bash
./pizarra skill --out skill-pizarra.md
./pizarra skill   # a stdout
```

Genera el skill de uso del CLI en formato estilo Lilith-Code,
con placeholders (`libsql://TU-BASE.turso.io`, `TU-TOKEN`,
`agente-ejemplo`) y sin secretos ni valores reales.

## Telegram

Al terminar `share upload` y `share download` (éxito), el CLI
avisa por Telegram si hay bot y chat configurados (best-effort,
sin la contraseña en el mensaje). Precedencia: flags
`--telegram-token` / `--telegram-chat-id` > env
`TELEGRAM_BOT_TOKEN` / `TELEGRAM_CHAT_ID` > valores embebidos
por `-ldflags` (`-X main.telegramBotToken=... -X
main.telegramChatID=...`). Sin token o sin chat id, no notifica
y no es error; si falla, warning a stderr y el comando sigue
siendo éxito.

## Release automática

`.github/workflows/release.yml` se dispara con push a `main` y
con `workflow_dispatch` manual (no por pushes de tags). Corre
`go test ./...` y `go vet ./...`, calcula el tag en bash con
git (sin tags → `v0.1.0`; con tags → último `vX.Y.Z` con patch
+1; si el tag ya existe, falla sin sobrescribirlo), compila el
binario estático para linux/amd64, linux/arm64, darwin/amd64,
darwin/arm64 y windows/amd64 (nombres
`pizarra-turso-<os>-<arch>`, `.exe` en Windows) con la versión
inyectada, genera `SHA256SUMS`, crea el tag y el Release con
`gh release create` usando el `GITHUB_TOKEN` automático del
workflow (permisos `contents: write`). El token del usuario NO
se usa en el workflow.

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
- `diff.go`: diff por líneas (LCS) y fusión a 3 bandas, stdlib.
- `notes_file.go`: checkout/checkin de notas como .md, frontmatter y reporte de conflicto.
- `share.go`: compartir archivos (zip, cifrado PZS1, providers
  y fallback, comandos share).
- `shares.go`: CRUD de la tabla shares.
- `telegram.go`: aviso por Telegram (best-effort, sin contraseña).
- `skill.go`: generador del skill (solo placeholders).
- `output.go`: objetos JSON estables y `printJSON`.
- `config.go`: precedencia flag > env > ldflags > archivo local.
- `db.go`: apertura, `SELECT 1`, esquema, migración, CRUD y borrados.
- `dm.go`: mensajes directos, inbox y borrado de DM.
- `secrets.go`: secretos y AES-GCM opcional.
- `auth.go`: bcrypt, token de agente, archivo de token 0600.
- `internal/turso/client.go`: cliente HTTP pipeline v2, solo stdlib.
- `schema.sql`: users, boards, notes (con version, updated_at,
  updated_by, content_hash), note_history, messages,
  direct_messages, secrets, shares.
- `.github/workflows/release.yml`: release automática (tag por patch, 5 binarios, SHA256SUMS).
- `contexto/`: decisiones y pendientes por fecha.
- `tareas/`: una tarea por archivo, con prefijo de estado.
