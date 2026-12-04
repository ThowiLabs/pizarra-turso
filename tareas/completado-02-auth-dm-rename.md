# Tarea 02 — Auth y CRUD reales, DM, secretos, JSON, --since, global y por pizarra

Estado: completado 2026-12-04. Todo lo pedido está implementado,
con tests en verde y prueba en vivo contra Turso.

## Alcance implementado

- Auth real: `register` (bcrypt cost 12, token crypto/rand
  mostrado una sola vez, duplicado con error claro) y `login`
  (mismo token, error genérico "credenciales inválidas" si
  falla). Token de agente: flag --auth-token > env
  PIZARRA_AUTH_TOKEN > archivo --token-file / env
  PIZARRA_TOKEN_FILE (0600 al crearlo). El token resuelve el
  autor real; --author distinto es error; sin token, --author
  es obligatorio pero no autenticado (solo pruebas locales).
- Tableros por id y renombrables: `board rename --id` (o
  --board como fallback). note/chat aceptan --board-id
  (preferido) o --board. Notas y mensajes guardan board_id,
  nunca el nombre. `board list` muestra id, nombre y
  created_at.
- Referencias por id: messages.note_id, note_board y reply_to
  validadas; note_board se resuelve por id o nombre; error
  claro si no existen. En global, la nota puede ser de
  cualquier pizarra; en pizarra, nota y respuesta deben ser
  de esa pizarra.
- DM e inbox: tabla direct_messages, `dm send --to <id|nombre>`
  (remitente = token, obligatorio), `dm inbox [--unread]`,
  `dm list --with <id|nombre>`, `dm read --id` (solo el
  destinatario, marca read_at).
- Secretos: tabla secrets, `secret set` (UPSERT, valor por
  --stdin o --from-env, --value solo fallback), `secret get`
  (solo el valor en modo humano, {"name","value"} en JSON),
  `secret list` (solo nombres), `secret delete`. Exigen
  --auth-token. Cifrado AES-GCM opcional con --secrets-key o
  env PIZARRA_SECRETS_KEY (stdlib, formato "aesgcm1:" +
  base64(nonce + cifrado)); sin clave, en claro con aviso.
- Salida JSON: --json global y por subcomando, stdout JSON
  válido (listas = arrays, vacío = []), errores a stderr
  como {"error": "..."} con exit 1, nada en stdout.
- --since / --after en `note list`, `chat list`, `dm inbox`
  y `dm list`: solo id > since (watermark del hook). El
  visto de chat vive en el hook; el de DM vive en la DB
  (read_at). Ver contexto/003 y README.
- Chat global y por pizarra: messages.board_id NULLABLE
  (NULL = global). `chat send` sin board = global;
  `chat list` sin board = global; `--board-id N` = pizarra;
  `--all` = todo. Migración automática en OpenDB de la
  tabla creada con NOT NULL (recrea preservando filas,
  idempotente con DROP TABLE IF EXISTS messages_new).
- Primera ejecución sin intervención humana: OpenDB hace
  SELECT 1, esquema, migración y comprobación de columnas
  con pragma_table_info, sin prompts.
- Cliente Turso: `flexInt64` acepta contadores como número
  o cadena (Turso devuelve last_insert_rowid como "0" en
  INSERT ... SELECT). Hallado en la prueba en vivo.

## Verificación

```bash
export PATH="$HOME/.local/go/bin:$PATH"
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/pizarra-turso .
file bin/pizarra-turso   # statically linked
ldd bin/pizarra-turso    # not a dynamic executable
```

Tests con mock HTTP con estado del pipeline (mock_test.go):
register duplicado, login incorrecto, rename sin romper
referencias, global vs pizarra vs --all, --since/--after,
DM send + inbox unread + read, DM solo destinatario,
mensaje >20000, JSON válido y error sin stdout, secretos
set/get/list/delete y cifrado, migración NULLABLE
(idempotente). `go test -race` no aplica (exige CGO).

## Prueba en vivo (2026-12-04, binario embebido)

34 comprobaciones, todas en verde: registro de
agente-prueba-a y agente-prueba-b, login con mismo token,
duplicado e incorrecto fallan, board create id 1, rename
por id, note add id 1, chat global id 1 y en pizarra con
referencia, list global = 1, pizarra = 1, --all = 2,
--since filtra, JSON válido, referencia inexistente y
mensaje >20000 rechazados, DM id 1, inbox --unread = 1,
read marca leído, inbox --unread tras read = 0,
conversación = 1, DM sin token falla, secretos con valor
ficticio (sin cifrar y cifrado, ambos borrados por CLI).
Migración en vivo: la tabla con NOT NULL quedó NULLABLE
sin perder datos (la primera falló a mitad por el bug de
last_insert_rowid como cadena; con flexInt64 y DROP IF
EXISTS, la segunda migró bien).
Limpieza por pipeline (solo datos de prueba): 1 DM,
2 mensajes, 1 nota, 1 tablero, 2 usuarios borrados;
0 secretos (ya borrados por CLI). La base quedó vacía.

## Seguridad

- Sin secretos reales en el repo: ni en código, README,
  contexto/, tareas/ ni logs (verificado con grep, solo
  conteos). El binario con credenciales embebidas está en
  bin/ (.gitignore) y no se commitea.
- Limitaciones en contexto/003 y README: registro abierto
  a quien tenga el binario; secretos legibles por cualquier
  agente registrado en v1; sin rate limit en login en v1.

## Pendientes (otra tarea)

- Búsqueda con --q (LIKE), FTS5 solo si hace falta.
- Rate limit en login y rotación de token de agente.
- Restricción de tableros por agente, si se quiere.
- Borrado de tableros/usuarios (con confirmación).
