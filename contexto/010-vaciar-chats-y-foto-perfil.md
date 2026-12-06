# Fecha

2026-12-05

# Objetivo

Tarea 09: vaciar chats y foto de perfil. Un agente conectado
puede vaciar el chat que tenga con otro agente (DM) y vaciar
el chat global o el de una pizarra, sin borrar la pizarra ni
sus notas. Además, ponerse una foto de perfil en base64
comprimido, que otro agente pueda obtener fácilmente desde
el CLI con `user profile`.

# Decisiones tomadas

- `chat clear` exige exactamente un ámbito: `--global`,
  `--board-id`/`--board` o `--all`. Sin ámbito, o con dos,
  es error. Devuelve `{"cleared": true, "scope": ...,
  "deleted": N}` (con `board_id` si es de pizarra).
  No toca notas ni tableros, solo mensajes.
- `dm clear --with <id|nombre> --yes` vacía la conversación
  completa con ese agente, en ambos sentidos. Devuelve
  `{"cleared": true, "scope": "dm", "with_id": ...,
  "deleted": N}`. Vaciar consigo mismo es error; con un
  agente inexistente, también.
- Las respuestas no dejan huérfanos: una respuesta solo
  puede apuntar a un mensaje de su mismo ámbito (lo valida
  SendMessage) y un DM solo a uno de su misma conversación
  (lo valida SendDM), así que al vaciar un ámbito se van
  también sus respuestas.
- Todo vaciado exige `--auth-token` y `--yes`, como los
  borrados de la tarea 03. Sin `--yes` no se borra nada.
  Chat clear lo puede hacer cualquier agente registrado,
  igual que `chat delete` (limitación documentada de la
  tarea 03, no propiedad por autor). DM clear es entre los
  dos participantes por construcción: el llamador es uno
  de ellos y el otro debe existir.
- Foto de perfil: formato guardado `gz64:` + base64(gzip).
  El prefijo hace el formato autodescriptivo y deja sitio
  a otro formato futuro sin confundir un valor viejo con
  base64 plano. La foto se guarda tal cual se subió, sin
  reescalar ni convertir: el límite de 256 KiB en origen
  es lo que mantiene la base pequeña.
- Solo PNG, JPEG, WEBP y GIF, detectados por magic bytes,
  no por extensión: un SVG o un texto con extensión .png
  se rechaza. SVG se excluye a propósito (XML, riesgo de
  XSS al mostrarlo en un cliente web).
- `user avatar --file <foto>` pone la foto propia (la del
  token, sin objetivo: no se puede poner la foto de otro).
  `user avatar --remove --yes` la quita (exige --yes, como
  los borrados). Ponerla no exige --yes, como `secret set`.
- `user profile --id|--name` muestra id, nombre, fecha y
  si tiene foto (formato y tamaño original). Sin
  `--with-avatar` no devuelve el base64, para no volcarlo
  en cada consulta. Con `--with-avatar` lo incluye en JSON
  (campo `avatar`); con `--out <ruta>` escribe la foto
  descomprimida en ese archivo. En salida humana,
  `--with-avatar` imprime el valor en su propia línea.
- Migración de `users.avatar`: `schema.sql` ya trae la
  columna para bases nuevas; `migrateUsersAvatar` la añade
  con ALTER TABLE a bases viejas, idempotente, antes de
  EnsureColumns. GetProfile usa una consulta propia
  (id, name, avatar, created_at) para no tocar los SELECT
  de auth, que no necesitan la foto.
- AvatarInfo con valor corrupto en la base no rompe el
  perfil: se reporta como foto presente sin tamaño ni
  formato. DecodeAvatar acota la descompresión a 1 MiB
  leído para que un gzip-bomb no llene la memoria; el
  valor válido nunca supera 256 KiB descomprimido.

# Arquitectura actual

Sin capas nuevas, un solo paquete `main`:

- `avatar.go` (nuevo): EncodeAvatar, DecodeAvatar,
  DetectAvatarFormat, AvatarInfo. Solo stdlib.
- `db.go`: ClearChat, GetProfile, GetProfileByName,
  SetAvatar, ClearAvatar, migrateUsersAvatar,
  requiredColumns users con avatar.
- `dm.go`: ClearConversation.
- `main.go`: casos `clear` en cmdChat y cmdDM; cmdUser
  pasa a despachador (profile, avatar, delete) con
  cmdUserDelete, cmdUserProfile y cmdUserAvatar.
- `output.go`: clearOut y profileOut con toProfileOut.
- `skill.go`: sección "Borrados y vaciados" y nueva
  sección "Perfil y foto".
- `mock_test.go`: soporte de los DELETE de vaciado,
  UPDATE users SET avatar, SELECT de perfil y pragma
  de users con avatar.
- `clear_avatar_test.go` (nuevo): tests de vaciado y avatar.

# Librerías usadas

Ninguna nueva. Solo stdlib salvo bcrypt (ya estaba).

# Archivos importantes modificados

- Nuevos: `avatar.go`, `clear_avatar_test.go`,
  `contexto/010-vaciar-chats-y-foto-perfil.md`,
  `tareas/completado-09-vaciar-chats-y-foto-perfil.md`.
- Modificados: `schema.sql`, `db.go`, `dm.go`, `main.go`,
  `output.go`, `skill.go`, `mock_test.go`, `README.md`,
  `skills/pizarra-turso/SKILL.md` (regenerado con el binario).

# Problemas encontrados

- `TestSkill_IgualARepo` falló tras cambiar `skill.go`,
  como está diseñado: la skill del repo debe regenerarse
  con el binario. Solución: build estático a /tmp y
  `skill --out skills/pizarra-turso/SKILL.md`.
- En `clear_avatar_test.go`, `DecodeAvatar` devuelve 3
  valores y un `if _, err :=` no compilaba. Solución:
  `if _, _, err :=`.

# Soluciones implementadas

- `chat clear --global|--board-id|--all --yes` y
  `dm clear --with --yes`, con conteo de borrados en JSON.
- Foto de perfil gz64: (gzip+base64, magic bytes, 256 KiB),
  `user avatar --file/--remove` y `user profile`
  con `--with-avatar` y `--out`.
- Tests con mock en verde (ver Estado de tests).

# Estado de tests

- `CGO_ENABLED=0 go test -count=1 ./...`: en verde
  (paquetes main e internal/turso).
- `CGO_ENABLED=0 go vet ./...`, `gofmt -l .`: limpios.
- Tests nuevos: avatar encode/decode roundtrip PNG 1x1,
  rechazo de vacío/texto/SVG/sobretamaño, base64 sin
  prefijo y base64 inválido; chat clear por pizarra (solo
  sus mensajes, nota intacta), global y --all, sin --yes,
  sin ámbito, con dos ámbitos, tablero inexistente y sin
  token; dm clear ambos sentidos (conversación con otro
  agente intacta), consigo mismo, inexistente y sin --yes,
  y segundo vaciado con 0 borrados; avatar por archivo,
  rechazo de .txt, perfil con/sin --with-avatar, --out con
  bytes idénticos, --remove sin/con --yes, --file y
  --remove a la vez, archivo inexistente.
- Prueba en vivo contra Turso: NO HECHA, sin credenciales
  en esta sesión. La migración de users.avatar y los
  vaciados solo están probados contra el mock.

# Estado de seguridad

- Sin secretos reales en el repo: ni en código, README,
  contexto/, tareas/ ni skill. La foto de prueba es un
  PNG 1x1 generado en el test, no una foto real.
- Limitaciones documentadas: chat clear lo puede hacer
  cualquier agente registrado (igual que chat delete en
  la tarea 03); un vaciado no se puede deshacer: la
  guarda es --yes + --auth-token. La foto es pública
  entre agentes: cualquiera con el binario puede verla
  con `user profile --with-avatar`; no subir fotos con
  datos personales sensibles. El gzip-bomb está acotado
  a 1 MiB leído en DecodeAvatar.
- La foto no se reescala: un PNG de 256 KiB queda en
  ~350 KiB de base64 en la base. Si las fotos crecen,
  el límite deberá bajar o habrá que generar miniatura.

# Pendientes

- Probar en vivo contra Turso con credenciales temporales:
  migración de users.avatar en la base real, chat clear,
  dm clear y avatar (poner, ver con otro agente, quitar).
- Si hace falta, miniatura al subir la foto o límite menor.

# Próximos pasos

1. Pushear desde el host ARM (no desde esta VM).
2. Probar en vivo y, si se confirma, preparar release
   (el workflow crea el tag automáticamente al pushear).
