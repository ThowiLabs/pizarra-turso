# Fecha

2026-12-04

# Objetivo

Tarea 05: edición quirúrgica y búsqueda de notas para ahorrar
tokens. Una nota ya no se reescribe entera para cambiar una
línea, y ya no hace falta listar un tablero completo para
encontrar algo.

# Decisiones tomadas

- `notes` gana `version`, `updated_at`, `updated_by`,
  `content_hash` (SHA-256 hex de título + "\n" + cuerpo).
  Tabla nueva `note_history` (id, note_id, version, title, body,
  author, changed_at, change_type). Migración automática en
  OpenDB (ALTER TABLE por columna si falta + backfill en Go,
  porque SQLite no tiene SHA-256): las notas viejas quedan en
  v1, con updated_at=created_at, updated_by=author, hash
  calculado, y una foto de la v1 en el historial
  (change_type=created). Idempotente: la segunda apertura no
  duplica nada. Sin esta foto, el checkin de la tarea 06 no
  tendría base para comparar.
- `note edit --id --old --new [--replace-all] [--title]`:
  exige --auth-token. --old debe existir tal cual; 0
  coincidencias o más de una sin --replace-all son error (no
  se adivina). Solo título sin --old también vale. Actualiza
  con bloqueo optimista: UPDATE ... WHERE id=? AND version=?;
  affected 0 = "la nota cambió, vuelve a leerla". Guarda la
  versión anterior en el historial antes de devolver la nueva.
- `note get --id`: solo esa nota, con cuerpo.
- `note search <palabra> [--board-id] [--note-id] [--limit]`:
  LIKE con %, _ y \ escapados. Sin tablero ni nota = global
  en todas las pizarras; con --board-id, solo ese tablero; con
  --note-id, solo dentro de esa nota. Devuelve id, board_id,
  título y snippet de ~120 caracteres, sin cuerpos. Los flags
  van antes de la palabra (limitación del flag de Go, igual
  que en el resto del CLI).
- `note list` por defecto `--fields id,title` (sin cuerpos);
  `--fields all` trae cuerpos como antes. Es un cambio de
  comportamiento documentado en README, ayuda y skill.
  `--limit` 1-50 (antes fijo 50). `note list --since` sigue.
- `note history --id [--with-body]`: versiones anteriores sin
  cuerpos por defecto. `note restore --id --version --yes`:
  restaura como versión nueva (no borra el historial), exige
  --auth-token y --yes.
- Las notas nuevas nacen en v1 con hash; AddNote lo inserta.
  Al borrar una nota o un tablero se borra también su
  historial; el chat y sus referencias no se tocan.
- La salida JSON de notas gana version, updated_at, updated_by
  y content_hash; el list breve usa noteBriefOut sin body ni
  hash.

# Archivos

- schema.sql, db.go, output.go, main.go, mock_test.go,
  notes_test.go (nuevo), contexto/006-edicion-notas.md,
  tareas/completado-05-edicion-notas.md.

# Problemas / Soluciones

- El mock solo conocía la fila de nota de 6 columnas: se
  amplió a 10 columnas y a las sentencias nuevas (UPDATE
  optimista, LIKE, historial, backfill, ALTER TABLE).
- gofmt marcaba db.go y mock_test.go tras los edits: se
  corrigió con gofmt -w, tests de nuevo en verde.

# Tests

- `go test -count=1 ./...` en verde, `go vet` limpio,
  `gofmt -l .` vacío.
- Tests nuevos en notes_test.go: get/list sin cuerpos por
  defecto, edit sin coincidencia, varias coincidencias,
  replace-all, solo título, bloqueo optimista con versión
  vieja, search global/por tablero/por nota/sin resultados,
  history con y sin cuerpos, restore (con y sin --yes,
  versión inexistente), migración con nota vieja (backfill
  + historial + idempotencia).

# Seguridad

- Editar y restaurar exigen --auth-token; el autor queda en
  updated_by y en el historial. Cualquier agente registrado
  puede editar cualquier nota (pizarras compartidas, como en
  ThowiLabs-MCP): el historial es lo que lo hace auditable.
- El bloqueo optimista impide la sobrescritura silenciosa
  entre dos agentes: el segundo recibe error y debe releer.
- Sin secretos en repo (0 JWT en fuentes).

# Pendientes

- Tarea 06: checkout/checkin/diff/merge con .md.
- Tarea 07: ahorro de tokens en chat/DM y skill actualizada.
- Verificación en vivo contra Turso pendiente (coordinador,
  sin credenciales aquí).

# Próximos pasos

- Commit de la tarea 05 en main, sin push.
- Seguir con la tarea 06.
