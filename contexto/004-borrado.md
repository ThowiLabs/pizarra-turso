# Fecha

2026-12-04

# Objetivo

Tarea 03: comandos de borrado por id, con confirmación
explícita y --auth-token, para poder limpiar datos de prueba
y dar de baja agentes. Hasta ahora solo `secret delete`
borraba algo; notas, tableros, mensajes, DMs y usuarios no
tenían borrado, así que la limpieza de la prueba en vivo
tuvo que hacerse por pipeline directo.

# Decisiones tomadas

- Todos los borrados son por id (`--id`, preferido; en
  `board delete` y `user delete` también se acepta el
  nombre como fallback, como en rename) y exigen dos
  cosas: `--auth-token` de un agente registrado y `--yes`
  como confirmación explícita. Sin `--yes` no se borra
  nada y el error lo dice. Sin token, error claro.
- Respuesta JSON estable en todos: `{"deleted": true,
  "id": ...}`. Borrar algo inexistente es error
  (`... con id N no existe`), no un éxito silencioso.
- `board delete --id N --yes`: borra en cascada. Las
  referencias a sus notas en mensajes globales se anulan
  (note_id NULL, note_board ''), los mensajes de esa
  pizarra y sus notas se borran, y por último el tablero.
  Se eligió cascada y no rechazo porque un tablero de
  prueba abandonado no debe bloquear su borrado, y la
  confirmación --yes ya es la guarda. Las notas se listan
  paginando con since, sin límite total (ver deuda).
- `note delete --id N --yes`: la nota desaparece, pero
  las referencias a ella en mensajes y DMs se anulan
  (note_id NULL, note_board ''), no se borra el historial
  de chat. Un mensaje que referenciaba la nota sigue
  existiendo, sin referencia.
- `chat delete --id N --yes`: el mensaje desaparece;
  las respuestas a él se quedan, con reply_to anulado
  (NULL), para no borrar el hilo.
- `dm delete --id N --yes`: solo un participante
  (remitente o destinatario) puede borrarlo; un tercero
  recibe error. Las respuestas a ese DM se quedan, con
  reply_to anulado.
- `user delete --id N --yes`: solo uno mismo. El token
  debe ser del usuario que se borra; borrar a otro
  agente está prohibido. Cascada documentada: se borran
  sus DMs (enviados y recibidos) y sus secretos; sus
  mensajes de chat conservan el nombre del autor como
  texto, porque no tienen FK a users.
- Las FK del esquema no se usan como cascada: SQLite no
  las aplica sin PRAGMA foreign_keys=ON y el cliente
  HTTP no lo activa. El borrado es manual y en orden
  en el código (referencias, hijos, padre), y schema.sql
  no cambia.
- Los tableros son compartidos en v1, igual que las
  pizarras y los secretos: cualquier agente registrado
  puede borrar una nota, un tablero o un mensaje, no
  solo su autor. La guarda es el token + --yes, no la
  propiedad. Solo en DM (participante) y en usuario
  (uno mismo) hay control de quién borra. Documentado
  como limitación.

# Arquitectura actual

Sin cambios de arquitectura: los métodos nuevos viven
donde ya vivía cada entidad.

- `db.go`: DeleteBoard (cascada), DeleteUser, DeleteNote,
  DeleteMessage.
- `dm.go`: DeleteDM (solo participante).
- `main.go`: casos `delete` en cmdBoard, cmdNote,
  cmdChat, cmdDM, nuevo cmdUser, helper confirmDelete.
- `output.go`: deleteOut `{"deleted": true, "id": ...}`.
- `mock_test.go`: soporte de los UPDATE de anulación y
  de los DELETE nuevos, con estado.

# Librerías usadas

Ninguna nueva. Solo stdlib salvo bcrypt (ya estaba).

# Archivos importantes modificados

- `db.go`, `dm.go`, `main.go`, `output.go`,
  `mock_test.go`, `main_test.go`.
- `README.md`, `contexto/004-borrado.md`,
  `tareas/completado-03-borrado.md`.
- `schema.sql` sin cambios (borrado manual en orden).

# Problemas encontrados

- Ninguno de lógica: los tests con mock pasaron a la
  primera tras formatear. `gofmt -l .` señaló db.go
  tras los edits; se corrigió con `gofmt -w db.go`.

# Soluciones implementadas

- Borrados por id con --auth-token y --yes en note,
  board (cascada), chat, dm (solo participante) y user
  (solo uno mismo), con JSON {"deleted": true, "id": ...}.
- Tests con mock con estado en verde, y limpieza en
  vivo de los datos de la prueba con los nuevos comandos
  (ver Estado de tests).

# Estado de tests

- `CGO_ENABLED=0 go test -count=1 ./...`: en verde
  (paquetes main e internal/turso).
- `CGO_ENABLED=0 go vet ./...`, `gofmt -l .`: limpios.
- Tests nuevos: borrar sin --yes falla y no borra;
  borrar inexistente falla con "no existe"; borrar sin
  --auth-token falla; nota borrada anula referencias y
  mantiene el chat; respuesta a mensaje borrado queda
  con reply_to nulo; tablero borrado en cascada (notas
  y mensajes de esa pizarra fuera, mensaje global sin
  referencia dentro); DM borrado por tercero falla y
  por destinatario funciona; usuario borrado por otro
  falla, auto-borrado funciona y el login después falla
  con "credenciales inválidas".
- Prueba en vivo contra Turso: NO HECHA, bloqueada.
  El binario anterior llevaba las credenciales
  temporales embebidas y era la única copia; al
  reconstruir el binario con el código nuevo, las
  credenciales no estaban en el entorno de esta sesión
  (ni TURSO_DATABASE_URL ni TURSO_AUTH_TOKEN) y el
  build quedó sin credenciales embebidas, sobrescribiendo
  la única copia que las tenía. No hay otra copia del
  binario con credenciales (el zip no incluye bin/) y
  las credenciales no se pueden extraer del binario
  nuevo porque ya no están ahí. Para hacer la limpieza
  en vivo hace falta que se vuelvan a pasar las
  credenciales temporales (como se hizo con los
  trabajadores anteriores) y reconstruir el binario
  con -ldflags desde env, sin escribir los valores en
  archivos ni en reportes. Pendiente de borrar en vivo:
  DM 2, mensajes 3 y 4, nota 2, tablero 2, usuarios 3
  (test-ejec-a) y 4 (test-ejec-b, por auto-borrado con
  su propio token tras login con la clave de la prueba).
  La base sigue con esos datos de prueba.
  Corrección posterior: la limpieza en vivo se hizo con las
  credenciales reenviadas (commit 6a79a85): DM 2, mensajes 3 y 4,
  nota 2, tablero 2 y usuarios 3 y 4 borrados; la base quedó vacía.

# Estado de seguridad

- Sin secretos reales en el repo: ni en código, README,
  contexto/, tareas/ ni logs. Verificado con grep (solo
  conteos, sin imprimir valores). El binario con
  credenciales embebidas está en bin/ (.gitignore) y no
  se commitea.
- Limitaciones documentadas: en v1 cualquier agente
  registrado puede borrar nota, tablero o mensaje
  (tableros compartidos); solo DM y usuario tienen
  control de quién borra. Un borrado no se puede
  deshacer: la guarda es --yes + --auth-token.

# Pendientes

- Búsqueda de notas/mensajes: LIKE con --q, o FTS5 si hace falta.
- Rate limit en login y rotación de token de agente.
- Restricción de tableros por agente, si se quiere.

# Próximos pasos

1. Pushear desde el host ARM (no desde esta VM).
2. Probar el hook con el binario y el flujo de token en archivo.
