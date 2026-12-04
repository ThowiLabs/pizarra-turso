# Fecha

2026-12-04

# Objetivo

Tarea 04: compartir archivos entre agentes sin que el modelo
sepa la URL real. `share upload <ruta>` comprime, cifra y sube
con fallback entre providers; el agente solo pasa el código
corto (8 caracteres) y otro agente descarga con
`share download --id <código>`. Además: `--help` completo de
todos los comandos, generador de `skill-pizarra.md`, aviso por
Telegram al terminar upload/download, y workflow de release
automática en GitHub Actions.

# Decisiones tomadas

- Entrada: archivo suelto o carpeta. Zip con archive/zip
  (stdlib): un archivo = una entrada con su nombre base; una
  carpeta = entradas con rutas relativas. Descompresión con
  guarda anti zip-slip (rechaza entradas absolutas o con `..`).
- Cifrado del zip entero con AES-GCM (stdlib), contraseña
  generada de 32 caracteres alfanuméricos con crypto/rand
  (~190 bits). Formato del blob: magic "PZS1" (4 B) | salt 16 B |
  nonce 12 B | ciphertext. Clave = SHA-256(contraseña).
  deuda-tecnica: la seguridad descansa en la entropía de la
  contraseña generada, no en KDF; el salt se guarda pero hoy no
  se usa en la derivación, para una futura derivación con
  Argon2id (habría que versionar el magic al cambiarla).
  `--no-encrypt` sube el zip sin cifrar; `--password` usa una
  dada en vez de generarla.
- Tabla nueva `shares` (schema.sql, auto-migración como las
  demás): id, code UNIQUE (8 caracteres), provider, url,
  file_id, file_name, size_bytes, password, sha256, created_at.
  El sha256 es del blob cifrado y se verifica tras descargar,
  antes de descifrar; si no coincide, error y no se escribe nada.
- shares es compartida como las pizarras y los secretos:
  cualquier agente registrado puede leer un registro por código
  y descargar con su contraseña. La contraseña se guarda en la
  base para que el receptor descargue solo con el código; quien
  tiene el token de Turso ya puede leerla por SQL, igual que los
  secretos sin cifrar. El archivo remoto va cifrado, así que sin
  la contraseña el contenido no se lee aunque se tenga la URL.
- Providers, orden de fallback (verificado en vivo 2026-12-04,
  ver Estado de pruebas): temp.sh, tmpfiles.org, onlyfiles.com,
  0x0.st, catbox.moe, litterbox.catbox.moe, pixeldrain (solo con
  API key: env PIXELDRAIN_API_KEY o --pixeldrain-key; sin key se
  salta, no es error). Cada intento fallido queda en `attempted`
  (JSON) y se prueba el siguiente, una sola vez cada uno.
  `--provider` fuerza uno solo y si falla es error, sin fallback.
  Timeout de subida 60 s por provider; descarga 120 s.
- gofile NO está en la cadena automática: solo con
  `--provider gofile`, para compartir con un humano. Su subida
  funciona (downloadPage), pero su descarga por CLI no existe:
  GET /contents es Premium-only (error-notPremium verificado en
  vivo) y el enlace directo del store devuelve HTML. El comando
  devuelve el link humano + nota clara, y `share download` de un
  registro gofile falla con error que dice "por navegador".
- NO se implementan file.io (API retirada en enero 2025),
  uguu.se ni transfer.sh (sin respuesta desde esta VM).
- `share delete --id --yes` borra solo el registro de Turso;
  el archivo remoto queda hasta expirar: los providers de la
  cadena no ofrecen borrado simple por API sin cuenta.
- Sin Turso configurado, `share upload` funciona en modo
  standalone y avisa que no se guardó el registro: el código y
  la contraseña solo existen en la salida de ese comando.
  `share list/info/delete` y `download --id` exigen Turso.
- Telegram: token de bot y chat id por ldflags
  (-X main.telegramBotToken / -X main.telegramChatID), con
  precedencia flags --telegram-token/--telegram-chat-id > env
  TELEGRAM_BOT_TOKEN/TELEGRAM_CHAT_ID > ldflags. notifyTelegram
  es best-effort: POST a sendMessage, timeout 10 s; sin token o
  sin chat id no notifica y no es error; si falla, warning a
  stderr y el comando sigue siendo éxito. Se notifica al terminar
  `share upload` y `share download` (éxito). El mensaje NUNCA
  lleva la contraseña del zip: solo nombre, tamaño, provider,
  código y URL. El token y el chat id los dará el usuario
  después; en esta tarea solo está el mecanismo con placeholders.
- `skill [--out skill-pizarra.md]`: genera el skill estilo
  Lilith-Code (name, description, when to use, comandos con
  ejemplos, --json, token en archivo 0600, share). Solo
  placeholders (libsql://TU-BASE.turso.io, TU-TOKEN,
  agente-ejemplo): nunca valores reales ni URLs reales.
- `--help` completo: `pizarra --help`, `-h`, `help`, sin
  argumentos y `<comando> --help` listan TODOS los comandos con
  descripción corta. Añadido `version`: variable `version`
  ("dev" por defecto, inyectada con -ldflags "-X
  main.version=<tag>"), comando `version` y flags `--version`/`-v`.
- Workflow de release (.github/workflows/release.yml): se
  dispara con push a main y workflow_dispatch manual; NO por
  pushes de tags (trigger solo rama main; el tag lo crea el
  workflow, sin bucle). Pasos: checkout (fetch-depth 0), setup
  Go 1.23, `go test ./...`, `go vet ./...`, cálculo de versión
  en bash con git (sin acciones de terceros para el versionado):
  sin tags → v0.1.0; con tags → último vX.Y.Z con patch +1; si
  el tag ya existe, falla con mensaje claro en vez de
  sobrescribirlo. Build CGO_ENABLED=0 para linux/amd64,
  linux/arm64, darwin/amd64, darwin/arm64, windows/amd64, nombres
  `pizarra-turso-<os>-<arch>` (.exe en Windows), con
  `-X main.version=<tag>`. Genera SHA256SUMS. Crea el tag, lo
  pushea y crea el Release con `gh release create` usando el
  GITHUB_TOKEN automático (permisos contents: write), con notas
  "Release automática desde main (<short-sha>)". El token del
  usuario NO se usa en el workflow.

# Arquitectura actual

Sin capas nuevas, un solo paquete `main`:

- `share.go`: zip, cifrado PZS1, providers y fallback,
  comandos share upload/download/list/info/delete, salida JSON.
- `shares.go`: CRUD de la tabla shares sobre el cliente Turso.
- `telegram.go`: resolveTelegram (flag > env > ldflags) y
  notifyTelegram (best-effort, 10 s).
- `skill.go`: texto del skill (solo placeholders) y cmdSkill.
- `main.go`: despacho de `share`, `skill` y `version`,
  `--version`/`-v`, ayuda completa.
- `schema.sql` + `db.go`: tabla shares y sus columnas en
  requiredColumns (auto-migración).
- `mock_test.go`: soporte de shares en el mock (pragma,
  INSERT/SELECT/DELETE).
- `.github/workflows/release.yml`: release automática.
- `share_test.go`, `main_test.go`: tests nuevos (ver abajo).

# Librerías usadas

Ninguna nueva. Solo stdlib salvo bcrypt (ya estaba).

# Archivos importantes modificados

- Nuevos: `share.go`, `shares.go`, `telegram.go`, `skill.go`,
  `share_test.go`, `.github/workflows/release.yml`,
  `contexto/005-compartir-archivos.md`,
  `tareas/completado-04-compartir-archivos.md`.
- Modificados: `schema.sql`, `db.go`, `main.go`,
  `mock_test.go`, `main_test.go` (test de version), `README.md`.

# Problemas encontrados

- `share download --url` chocaba con el flag común `--url` de
  Turso en el mismo FlagSet (el paquete flag hace panic por
  flag duplicado). Solución: helper addCommonFlagsNoURL para
  ese subcomando (la URL de Turso llega por flags globales,
  env o ldflags). Documentado en share.go.
- El mock interceptaba el DELETE de shares: la rama SELECT
  usaba `strings.Contains(sql, "FROM shares WHERE code = ?")`
  y "DELETE FROM shares WHERE code = ?" contiene esa subcadena,
  así que devolvía affected 0 y el borrado parecía no existir.
  Solución: la rama SELECT exige prefijo "SELECT".
- catbox.moe y litterbox devuelven EOF desde esta VM (la
  conexión se cierra sin respuesta); quedan en la cadena con
  timeout y fallback, no cuelgan el CLI.

# Soluciones implementadas

- share upload/download/list/info/delete con zip + AES-GCM,
  contraseña generada, fallback entre 7 providers (+ gofile
  solo humano), sha256, modo standalone, JSON en todo.
- --help completo, skill, Telegram best-effort sin contraseña,
  version inyectable, workflow de release con versionado
  automático por patch.

# Estado de tests

- `CGO_ENABLED=0 go test -count=1 ./...`: en verde (main e
  internal/turso). `go vet`, `gofmt -l .`: limpios.
- Tests nuevos: roundtrip zip+cifrar+descifrar+descomprimir
  (archivo y carpeta, zip-slip rechazado), contraseña incorrecta
  falla, fallback (primer provider falla, segundo OK; todos
  fallan → error con los 2 intentos), parseo /dl/ de tmpfiles
  (relativo y absoluto), descarga temp.sh por POST (GET
  devuelve HTML y se rechaza), ayuda con todos los comandos
  (global, sin args, help, -h, por subcomando), skill sin
  secretos (sin "eyJ", sin host real, con placeholders),
  Telegram sin config no notifica (precedencia flag > env >
  ldflags; token falso falla), upload/download con mock de
  Turso (registro, list, info, sha256 corrupto → error y nada
  escrito, delete), upload standalone sin Turso (stored=false
  y aviso), gofile sin descarga CLI, version (comando, --version,
  -v, ayuda).
- Workflow: YAML validado con `python3 -c yaml.safe_load`
  (trigger push main + workflow_dispatch, permisos
  contents: write, 6 pasos, Go 1.23). `go build` con
  `-X main.version=v0.0.0-test` funciona: `version` y
  `--version` imprimen v0.0.0-test.

# Estado de pruebas en vivo (2026-12-04, desde esta VM, archivo pequeño)

- temp.sh: subida OK (primero de la cadena), descarga por POST
  OK, bytes idénticos tras descifrar; contraseña incorrecta
  falla con "no se pudo descifrar (contraseña incorrecta o
  archivo corrupto)", exit 1. Carpeta con 2 archivos también OK.
- tmpfiles.org: subida OK; descarga por /dl/ OK, bytes idénticos.
- onlyfiles.com: subida OK; descarga por /dl/ OK, bytes idénticos.
- 0x0.st: falla, HTTP 503: "uploads disabled because it's been
  almost nothing but AI botnet spam for the past few months.
  will be back with a few changes at some point. no ETA."
- catbox.moe: falla, Post "https://catbox.moe/user/api.php": EOF.
- litterbox.catbox.moe: falla, Post
  "https://litterbox.catbox.moe/resources/internals/api.php": EOF.
- pixeldrain sin API key: error claro "pixeldrain: falta la API
  key (PIXELDRAIN_API_KEY o --pixeldrain-key)". No probado con
  key: no hay ninguna.
- gofile: subida OK, downloadPage generada; descarga por CLI no
  intentada por diseño (Premium-only).
- Los archivos de prueba quedan en los providers hasta expirar
  (temp.sh 3 días, tmpfiles ~60 min); no se pueden borrar por API.
  Sin Turso en la prueba: modo standalone, registro no guardado.

# Estado de seguridad

- Sin secretos reales en el repo: ni en código, README,
  contexto/, tareas/, skill ni workflow. Verificado con grep
  (0 "eyJ" en fuentes excluyendo .git/bin, sin host Turso real,
  sin token de Telegram). El binario en bin/ (.gitignore) no se
  commitea; las contraseñas generadas en las pruebas en vivo
  solo existen en la salida de esos comandos y en /tmp, no en
  el repo. El workflow usa solo GITHUB_TOKEN automático.
- Limitaciones documentadas: shares compartida (cualquier
  agente registrado lee cualquier registro); la contraseña se
  guarda en la base; el cifrado descansa en la entropía de la
  contraseña (SHA-256, sin Argon2id; ver deuda-tecnica);
  `share delete` no borra el archivo remoto; gofile sin
  descarga por CLI.

# Pendientes

- Argon2id para derivar la clave del zip (versionar el magic
  PZS1 → PZS2 al cambiar la derivación).
- Borrado remoto del archivo al hacer `share delete`, si algún
  provider lo ofrece con token propio.
- Probar pixeldrain con API key real y catbox/litterbox desde
  otra red (desde esta VM dan EOF).
- Búsqueda de notas/mensajes: LIKE con --q, o FTS5 si hace falta.
- Rate limit en login y rotación de token de agente.

# Próximos pasos

1. El usuario debe dar el token de bot de Telegram y el chat id
   para embeberlos al compilar (-ldflags) o por env; sin ellos
   no hay aviso, y no es error.
2. Pushear desde el host ARM (no desde esta VM): al hacer push
   a main, el workflow crea el tag v0.1.0 (no hay tags) y el
   Release con los 5 binarios + SHA256SUMS. Commits 5b375aa y
   6a79a85 (tarea 03) siguen sin pushear: van en el mismo push.
3. Probar el hook con el binario y el flujo de token en archivo.
