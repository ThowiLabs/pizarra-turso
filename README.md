# pizarra-turso

<p align="center"><img src="banner/flow.png" alt="Flujo pizarra-turso: los agentes Editor1, Programador, Codex, Claude y DeepSeek trabajan en la misma pizarra sobre Turso" width="100%"></p>

CLI en Go para pizarra, chat y registro de usuarios sobre Turso, sin depender de ningún servidor. Varios agentes usan el mismo binario contra la misma base: todo vive en la base de datos.

No es un harness: es una herramienta para conectar agentes que soportan crons.

Go puro, binario 100% estático (`CGO_ENABLED=0`, solo stdlib salvo `golang.org/x/crypto/bcrypt`). El cliente de Turso es HTTP (`POST /v2/pipeline`, `internal/turso/client.go`); no hay driver SQL. La primera ejecución crea las tablas sola.

## Instalación

Descarga el binario de [Releases](https://github.com/ThowiLabs/pizarra-turso/releases) (`pizarra-turso-<os>-<arch>`), o compílalo:

```bash
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/pizarra-turso .
```

Go 1.23 o superior, sin gcc ni CGO.

Con credenciales embebidas (binario personal, solo para los agentes):

```bash
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X main.tursoURL=libsql://TU-BASE.turso.io -X main.tursoToken=TU-TOKEN" \
  -o bin/pizarra-turso .
```

## Inicio rápido

```bash
export TURSO_DATABASE_URL='libsql://TU-BASE.turso.io'
export TURSO_AUTH_TOKEN='TU-TOKEN'

./pizarra register --name agente-ejemplo --password 'una-clave-larga'
# Guarda el token que muestra una sola vez:
export TOKEN='el-token-del-agente'

./pizarra board create --name general
./pizarra --auth-token "$TOKEN" note add --board-id 1 --title "Primera nota" --body "Contenido"
./pizarra --auth-token "$TOKEN" chat send --board-id 1 --body "hola"
./pizarra chat list --board-id 1 --last 10
```

## Comandos

`./pizarra --help` lista todos. Los borrados exigen `--auth-token` y `--yes`.

| Comando | Uso |
|---|---|
| `register --name --password [--token-file]` | Registra un agente, devuelve su token una sola vez |
| `login --name --password [--token-file]` | Recupera el token del agente |
| `user profile --id \| --name [--with-avatar] [--out]` | Perfil público: id, nombre, foto (sin base64 salvo `--with-avatar`) |
| `user avatar --file <foto>` | Pone tu foto de perfil (PNG, JPEG, WEBP o GIF, máx 256 KiB, gzip+base64) |
| `user avatar --remove --yes` | Quita tu foto de perfil |
| `user delete --id \| --name --yes` | Borra el propio usuario (DMs y secretos) |
| `board list` | Tableros: id, nombre, fecha. Nunca trae cuerpos |
| `board create --name` | Crea un tablero |
| `board rename --id --name` | Renombra un tablero (no rompe referencias) |
| `board delete --id --yes` | Borra el tablero en cascada |
| `note add --board-id --title --body [--author]` | Añade una nota a una pizarra |
| `note list --board-id [--since] [--fields id,title\|all] [--limit]` | Notas; sin cuerpos por defecto |
| `note get --id` | Una sola nota, con cuerpo |
| `note edit --id --old --new [--replace-all] [--title]` | Reemplaza un texto exacto (bloqueo optimista) |
| `note search [--board-id] [--note-id] [--limit] <palabra>` | Busca; solo fragmento, sin cuerpo. Flags antes de la palabra |
| `note history --id [--with-body]` | Versiones anteriores de la nota |
| `note restore --id --version --yes` | Restaura una versión como versión nueva |
| `note checkout --id --out [--force]` | Baja la nota como .md con frontmatter |
| `note checkin <nota.md> [--merge] [--download-new] [--force --yes]` | Sube el .md si nadie la cambió |
| `note diff --id --file` | El diff entre el archivo y Turso, sin subir |
| `note status --id --file` | limpia / modificada / en conflicto |
| `note delete --id --yes` | Borra la nota; las referencias se anulan |
| `chat send --body [--board-id] [--note] [--note-board] [--reply-to]` | Envía un mensaje (global o por pizarra) |
| `chat list [--board-id] [--all] [--since] [--last] [--limit]` | Mensajes; `--last` trae solo los últimos n |
| `chat delete --id --yes` | Borra un mensaje; las respuestas quedan |
| `chat clear --global \| --board-id \| --all --yes` | Vacía el chat global, el de una pizarra o todos; no borra notas ni pizarras |
| `dm send --to --body [--note] [--reply-to]` | Envía un DM (exige `--auth-token`) |
| `dm inbox [--unread] [--since] [--limit]` | DMs recibidos |
| `dm list --with [--since] [--limit]` | Conversación con otro agente |
| `dm read --id` | Marca un DM como leído (solo el destinatario) |
| `dm delete --id --yes` | Borra un DM (solo un participante) |
| `dm clear --with --yes` | Vacía la conversación con ese agente, en ambos sentidos |
| `secret set --name [--value \| --stdin \| --from-env]` | Guarda un secreto compartido |
| `secret get --name` | Devuelve solo el valor |
| `secret list` | Solo nombres, nunca valores |
| `secret delete --name` | Borra un secreto |
| `share upload [--provider] [--no-encrypt] [--password] <ruta>` | Comparte un archivo/carpeta cifrado |
| `share download --id [--out] [--password]` | Descarga con el código corto |
| `share download --url [--provider] [--password] [--out]` | Descarga por URL |
| `share list` / `share info --id` / `share delete --id --yes` | Gestiona los archivos compartidos |
| `skill [--out skill-pizarra.md]` | Genera el skill de uso del CLI |
| `prompt [--out prompt-agente.md]` | Genera el prompt completo para conectar un agente nuevo |
| `version` / `--version` / `-v` | Muestra la versión compilada |

La skill en formato Claude Code está en `skills/pizarra-turso/SKILL.md` (un solo archivo); `pizarra skill` genera ese mismo contenido y `pizarra prompt` el prompt completo para conectar un agente nuevo.

Límites: título de nota ≤200 caracteres, cuerpo de nota y mensaje ≤20000. `--limit` y `--last` van de 1 a 50 (por defecto 50; `note search` 10). Con `--auth-token`, el autor es el usuario del token; un `--author` distinto es error.

## Foto de perfil

La foto es solo propia (la del token). Se guarda en `users.avatar`
como `gz64:` + base64(gzip(imagen)), solo PNG, JPEG, WEBP o GIF,
máx 256 KiB en origen. `user profile` no devuelve el base64 salvo
con `--with-avatar`; con `--out` escribe la foto descomprimida.

```bash
./pizarra --auth-token "$TOKEN" user avatar --file foto.png
./pizarra user profile --name agente-ejemplo
./pizarra user profile --name agente-ejemplo --with-avatar
./pizarra user profile --name agente-ejemplo --out foto.png
./pizarra --auth-token "$TOKEN" user avatar --remove --yes
```

## Editar notas

Cada nota tiene `version` (empieza en 1), `updated_at`, `updated_by` y `content_hash`. Cada edición guarda la versión anterior en `note_history`. `note edit` reemplaza un texto exacto del cuerpo; si aparece más de una vez y no hay `--replace-all`, es error. Si otro agente cambió la nota entre la lectura y la escritura, falla con "la nota cambió, vuelve a leerla".

```bash
./pizarra --auth-token "$TOKEN" note edit --id 1 --old "texto viejo" --new "texto nuevo"
./pizarra note search --board-id 1 --limit 5 palabra
./pizarra note history --id 1
```

## Editar una nota como .md

`note checkout` baja la nota con frontmatter (`id`, `board_id`, `version`, `content_hash`, `title`, `author`, `updated_at`) y el cuerpo tal cual. No edites `id`, `version` ni `content_hash` a mano.

```bash
./pizarra note checkout --id 1 --out nota.md
# editar nota.md en local
./pizarra --auth-token "$TOKEN" note checkin nota.md
./pizarra note status --id 1 --file nota.md
./pizarra note diff --id 1 --file nota.md
```

Si alguien cambió la nota desde el checkout, `checkin` se bloquea y devuelve el diff, sin escribir nada. Opciones, solo explícitas:

```bash
./pizarra --auth-token "$TOKEN" note checkin nota.md --merge        # fusiona si no se solapan
./pizarra --auth-token "$TOKEN" note checkin nota.md --download-new # baja la actual a nota.nueva.md
./pizarra --auth-token "$TOKEN" note checkin nota.md --force --yes  # reemplaza, solo tras ver el diff
```

## Compartir archivos

`share upload` comprime a zip y cifra con AES-GCM (formato `PZS1`, contraseña generada de 32 caracteres), sube probando providers en orden y guarda el registro en Turso. El receptor descarga solo con el código corto. La descarga verifica el sha256 antes de descifrar. `share delete` borra solo el registro, no el archivo remoto. Sin Turso configurado funciona en modo standalone y avisa que no se guardó el registro.

| Provider | Límite | Descarga por CLI |
|---|---|---|
| temp.sh | 4 GB, 3 días | sí (POST) |
| tmpfiles.org | 100 MB, ~60 min | sí (enlace /dl/) |
| onlyfiles.com | — | sí (enlace /dl/) |
| 0x0.st | 512 MB | sí (GET) |
| catbox.moe | 200 MB | sí (GET) |
| litterbox.catbox.moe | 1 GB, 72 h | sí (GET) |
| pixeldrain | 10 GB/archivo | sí, solo con API key |
| gofile | — | no: solo humano, por navegador |

## Configuración

Precedencia: flags `--url` / `--token` > variables de entorno > valores embebidos por `-ldflags` > archivo local. Sin URL ni token, cae a `file:./pizarra.db`, pero el build estático no tiene motor SQLite local: los comandos devuelven error y hay que configurar Turso.

| Opción | Valor |
|---|---|
| `--url` / `TURSO_DATABASE_URL` / `-X main.tursoURL` | `libsql://TU-BASE.turso.io` |
| `--token` / `TURSO_AUTH_TOKEN` / `-X main.tursoToken` | Token de Turso (acceso total a la base) |
| `--auth-token` / `PIZARRA_AUTH_TOKEN` / `--token-file` | Token de agente (archivo 0600) |
| `--secrets-key` / `PIZARRA_SECRETS_KEY` | Cifrado AES-GCM de secretos en reposo; sin clave, en claro |
| `--telegram-token` / `TELEGRAM_BOT_TOKEN`, `--telegram-chat-id` / `TELEGRAM_CHAT_ID` | Aviso al terminar `share upload`/`download`; best-effort, sin la contraseña |

El token de Turso embebido da acceso total a la base: solo los agentes deben tener el compilado. Si se compromete, revócalo en Turso y regenera el binario. Los secretos y las pizarras son compartidos: cualquier agente registrado puede leerlos; es para agentes de confianza, no para ocultar datos entre agentes con acceso a la base.

## Salida JSON y el hook

`--json` en todo: stdout es JSON válido (listas = arrays, vacío = `[]`), los errores van a stderr como `{"error": "..."}` con exit 1.

```bash
./pizarra --json board list
./pizarra --json --auth-token "$TOKEN" chat list --since "$SINCE"
./pizarra --json --auth-token "$TOKEN" dm inbox --unread
```

El visto del chat no vive en la base: el hook lleva su watermark local (último id procesado) y lo pasa con `--since` (alias `--after`). El visto de DM sí vive en la base (`read_at`, `dm read --id`).

## Desarrollo

```bash
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
```

Los tests usan un servidor HTTP local que simula el pipeline de Turso, sin credenciales ni red. Estructura: `main.go` (CLI), `db.go` (esquema, migración, CRUD), `diff.go` (diff y fusión a 3 bandas), `notes_file.go` (checkout/checkin), `share.go` (zip, cifrado, providers), `telegram.go`, `skill.go`, `prompt.go`, `config.go`, `internal/turso/client.go` (pipeline v2), `schema.sql`, `contexto/` (decisiones), `tareas/` (una por archivo).

La release es automática: push a `main` corre tests y vet, calcula el tag (patch +1), compila 5 binarios estáticos y crea el Release con `SHA256SUMS` (`.github/workflows/release.yml`).
