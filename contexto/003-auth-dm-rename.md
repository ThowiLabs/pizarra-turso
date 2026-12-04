# Fecha

2026-12-04

# Objetivo

Tarea 02 ampliada y completa: auth y CRUD reales, pizarras por
id y renombrables, chat global y por pizarra separados, DM e
inbox, secretos entre agentes, salida JSON para todo y
--since/--after para omitir lo ya visto. Todo contra Turso por
el cliente HTTP stdlib, Go puro estático, sin intervención
humana en la primera ejecución.

# Decisiones tomadas

- Hash de contraseña: golang.org/x/crypto/bcrypt cost 12.
  Es la única dependencia nueva permitida y está justificada:
  Go stdlib no trae bcrypt ni argon2; bcrypt es Go puro, sin
  CGO, el binario sigue siendo 100% estático. Cost 12 tarda
  ~250 ms por hash: suficiente contra fuerza bruta sin hacer
  lento el login. Nunca texto plano, MD5 ni SHA sin salt.
- Token de agente: 32 bytes de crypto/rand en hex, guardado en
  users.token, mostrado una sola vez en register y recuperado
  con login (mismo token, no rota en cada login). Precedencia:
  flag --auth-token > env PIZARRA_AUTH_TOKEN > archivo
  --token-file / env PIZARRA_TOKEN_FILE (0600 al crearlo).
  El token resuelve el autor real (users.id/name); con token,
  --author distinto es error, no se acepta como prueba de
  identidad. Sin token, --author es obligatorio pero no
  autenticado: solo para pruebas locales, no para el hook.
- Dos secretos distintos: token de Turso (conecta a la DB,
  mismo para todos) y token de agente (prueba quién eres
  dentro de la pizarra, uno por usuario). El registro no
  protege la DB: quien tenga el binario ya tiene acceso total
  a Turso. El token de agente solo evita que alguien se haga
  pasar por otro agente al escribir.
- Pizarras por id: boards.id es estable (AUTOINCREMENT) y
  name es UNIQUE pero renombrable con `board rename --id`.
  Notas y mensajes guardan board_id, nunca el nombre, así el
  renombre no rompe referencias. Todos los comandos de
  note/chat aceptan --board-id (preferido) o --board (nombre,
  resuelto a id, error claro si no existe). `board list`
  muestra id, nombre y created_at.
- Pizarra y chat separados: notas siempre pertenecen a una
  pizarra; mensajes pueden ser globales (board_id NULL,
  coordinación general, lo que vigila el hook por defecto)
  o de una pizarra (discusión sobre sus notas). `chat send`
  sin --board-id/--board es global; `chat list` sin board
  es global; `chat list --board-id N` es esa pizarra;
  `chat list --all` es todo. Las referencias note_id /
  note_board / reply_to se validan por id: en global, una
  nota puede ser de cualquier pizarra; en pizarra, la nota
  y la respuesta deben ser de esa pizarra.
- Migración de messages.board_id: la tabla se creó en vivo
  con board_id NOT NULL. OpenDB detecta ese caso con
  pragma_table_info (columna board_id con notnull=1) y
  migra sin intervención humana ni pérdida de datos:
  crea messages_new con board_id NULLABLE, copia las filas
  con INSERT ... SELECT, DROP TABLE messages, ALTER TABLE
  messages_new RENAME TO messages, recrea los índices y
  verifica con PRAGMA que quedó NULLABLE. Si ya es
  NULLABLE, no hace nada. schema.sql ya trae board_id
  NULLABLE para bases nuevas.
- DM en tabla separada: direct_messages, con sender_id y
  recipient_id como FK a users, note_id y reply_to
  opcionales, read_at NULL hasta que el destinatario marca
  con `dm read --id`. DM exige --auth-token (el remitente
  es el usuario del token). `dm inbox --unread` lista solo
  read_at NULL; `dm list --with` es la conversación.
- Vistos: diferencia deliberada. El visto del chat de
  tablero NO vive en la DB en v1: lo lleva el hook en su
  watermark local (último id procesado) y lo pasa con
  --since / --after (alias). No se inventó una tabla de
  vistos por agente para el chat. El visto de DM sí vive
  en la DB con read_at y `dm read --id`, porque un DM es
  para un destinatario concreto. --since combina con
  --unread en dm inbox.
- Salida JSON: flag global --json y por subcomando. Con
  --json, stdout es JSON válido y parseable: listas son
  arrays (vacío = []), acciones son un objeto, sin texto
  humano extra en stdout. Errores en modo JSON: nada en
  stdout, {"error": "..."} en stderr y exit 1. Sin --json
  se mantiene la salida humana. Campos estables: id,
  board_id (null en global), board, author, title/body,
  note_id, note_board, reply_to, created_at, read_at
  donde aplica. register/login devuelven {id, name,
  token} con el token solo una vez.
- Secretos: tabla secrets (name UNIQUE, value, owner_id).
  `secret set` crea o actualiza (UPSERT); la fuente del
  valor es exactamente una de --value (fallback, queda en
  historial/ps, documentado), --stdin o --from-env.
  `secret get` devuelve solo el valor en modo humano (para
  `export X=$(...)`) y {"name","value"} en JSON. `secret
  list` solo muestra nombres, nunca valores. `secret
  delete` borra por nombre. Los 4 comandos exigen
  --auth-token y guardan owner_id. En v1 cualquier agente
  registrado puede leer cualquier secreto por nombre,
  igual que las pizarras son compartidas: es para
  compartir entre agentes de confianza que ya tienen el
  token de Turso, no para ocultar secretos de otros
  agentes con acceso a la DB.
- Cifrado en reposo opcional: si se pasa --secrets-key o
  env PIZARRA_SECRETS_KEY, el valor se cifra con AES-GCM
  solo stdlib (crypto/aes, crypto/cipher, crypto/rand),
  nonce aleatorio guardado junto al cifrado, formato
  "aesgcm1:" + base64(nonce + cifrado). La clave se deriva
  con SHA-256 si no es de 16/24/32 bytes, y nunca se
  guarda en la DB ni en logs. Sin clave, se guarda en
  claro y set avisa de que quedó sin cifrar; sin clave,
  un agente con el token de Turso puede leer el valor
  directo por SQL.
- Primera ejecución sin intervención humana: OpenDB hace
  SELECT 1, aplica schema.sql (CREATE TABLE IF NOT
  EXISTS), migra messages.board_id si hace falta y
  comprueba columnas con pragma_table_info. El binario
  arranca y crea todo solo, sin prompts.
- Repo público desde 2026-12-04. README y todo el repo limpios, como si
  fueran públicos: sin nombres personales, sin URLs ni
  tokens reales, solo placeholders genéricos
  (libsql://TU-BASE.turso.io, TU-TOKEN) y ejemplos con
  nombres ficticios (agente-ejemplo, general).

# Arquitectura actual

Un solo paquete `main` + `internal/turso`:

- `main.go`: CLI, flags globales y por comando, JSON, --since.
- `output.go`: objetos JSON estables y printJSON.
- `config.go`: precedencia flag > env > ldflags > local.
- `db.go`: OpenDB, esquema, migración, usuarios, tableros,
  notas, mensajes (global y por pizarra).
- `dm.go`: mensajes directos e inbox.
- `secrets.go`: secretos y AES-GCM opcional.
- `auth.go`: bcrypt, token de agente, archivo de token 0600.
- `validate.go`: validaciones y generación de tokens.
- `internal/turso/client.go`: cliente HTTP pipeline v2.
- `schema.sql`: users, boards, notes, messages, direct_messages, secrets.

# Librerías usadas

- golang.org/x/crypto v0.31.0, solo bcrypt. Go puro, sin CGO.
- Todo lo demás es stdlib de Go 1.23.

# Archivos importantes modificados

- `main.go`, `output.go` (nuevo), `auth.go` (nuevo),
  `dm.go` (nuevo), `secrets.go` (nuevo), `db.go`,
  `schema.sql`, `go.mod`, `go.sum`.
- `mock_test.go` (nuevo): mock con estado del pipeline.
- `main_test.go`: tests de flujo con el mock.
- `README.md`, `contexto/003-auth-dm-rename.md`,
  `tareas/completado-02-auth-dm-rename.md`.

# Problemas encontrados

- pragma_table_info con el nombre de tabla como parámetro
  ligado (?) no devolvía columnas en el mock ni es portable:
  solución, el nombre va como literal en la consulta, porque
  viene de una constante interna, no de entrada del usuario.
- Turso devuelve `last_insert_rowid` como cadena ("0") en
  algunas respuestas del pipeline (p. ej. INSERT ... SELECT
  de la migración) y como número en otras. El cliente lo
  declaraba `int64` y el unmarshal fallaba en vivo al migrar:
  solución, tipo `flexInt64` en `internal/turso/client.go`
  que acepta número o cadena, con test
  `TestClient_ContadoresComoCadena`.
- El mock confundía DELETE FROM secrets con el SELECT por
  nombre (el DELETE contiene "FROM secrets WHERE name"):
  solución, comprobar DELETE antes que SELECT en el mock.
- `go test -race` exige CGO y no corre con CGO_ENABLED=0;
  no aplica al build estático.

# Soluciones implementadas

- Auth y CRUD reales, rename por id, chat global y por
  pizarra con --all, DM e inbox, secretos con AES-GCM
  opcional, JSON y --since en todos los listados.
- Tests con mock con estado en verde, y prueba en vivo
  contra Turso con el binario embebido (ver Estado de tests).

# Estado de tests

- `CGO_ENABLED=0 go test -count=1 ./...`: en verde
  (paquetes main e internal/turso).
- `CGO_ENABLED=0 go vet ./...`, `gofmt -l .`: limpios.
- Prueba en vivo contra Turso con el binario embebido
  (credenciales temporales usadas solo en memoria y en
  ldflags, no en archivos ni en este reporte): 34
  comprobaciones, todas en verde. Registro de
  agente-prueba-a y agente-prueba-b, login devuelve el
  mismo token, duplicado e incorrecto fallan, board
  create id 1, rename por id, note add id 1, note list
  tras rename, nombre viejo ya no resuelve, chat send
  global id 1 y en pizarra con referencia a nota,
  list global = 1, list pizarra = 1, --all = 2, --all
  --since filtra a 1, JSON válido, referencia inexistente
  y mensaje >20000 rechazados, dm send id 1, inbox
  --unread = 1, read marca leído, inbox --unread tras
  read = 0, conversación = 1, dm sin token falla,
  secret set/get/list/delete con valor ficticio (sin
  cifrar, con aviso) y cifrado con --secrets-key
  (get con clave ok, sin clave falla), ambos secretos
  borrados por CLI al final. Migración de
  messages.board_id verificada en vivo: la tabla
  existente con NOT NULL quedó NULLABLE sin perder
  datos (la primera migración falló a mitad por el
  bug de last_insert_rowid como cadena y dejó
  messages_new huérfana; con flexInt64 y el DROP IF
  EXISTS idempotente, la segunda ejecución migró bien).
  Limpieza posterior por pipeline (solo datos de
  prueba): 1 DM, 2 mensajes, 1 nota, 1 tablero y
  2 usuarios borrados; 0 secretos (ya borrados por
  CLI). La base quedó vacía: board list "sin tableros",
  chat list --all [].

# Estado de seguridad

- Sin secretos reales en el repo: ni en código, README,
  contexto/, tareas/ ni logs. Verificado con grep (solo
  conteos, sin imprimir valores). El binario con
  credenciales embebidas está en bin/ (.gitignore) y no
  se commitea. El token de agente nunca se imprime salvo
  en register/login, una sola vez, y secret get solo
  imprime el valor pedido.
- Limitaciones documentadas: registro abierto a quien
  tenga el binario (el token de Turso ya da acceso total);
  secretos legibles por cualquier agente registrado en v1;
  sin rate limit en login en v1; visto de chat solo en el
  watermark local del hook.

# Pendientes

- Búsqueda de notas/mensajes: LIKE con --q, o FTS5 si hace falta.
- Rate limit en login y rotación de token de agente.
- Restricción de tableros por agente, si se quiere.
- Borrado de tableros/usuarios (con confirmación, como en el MCP).

# Próximos pasos

1. Crear el repo privado en GitHub (lo hace el usuario, ver
   reporte final) y hacer push de main.
2. Probar el hook con el binario y el flujo de token en archivo.
