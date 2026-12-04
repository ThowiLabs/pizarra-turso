# 007 — Bajar, editar y subir notas como .md (tarea 06)

Fecha: 2026-12-04
Estado: completado (commit local, sin push)

## Objetivo

Editar una nota en un archivo .md local y subirla con control
de conflictos: si alguien la modificó desde el checkout, la
subida se bloquea y devuelve el diff; se puede fusionar, bajar
la versión nueva o reemplazarla solo con confirmación explícita.

## Decisiones

- Formato .md: frontmatter YAML al inicio con `id`, `board_id`,
  `version`, `content_hash`, `title`, `author`, `updated_at`, y
  luego el cuerpo tal cual (sin añadir ni quitar saltos: el
  round-trip checkout/checkin es exacto, o un checkin sin
  cambios daría falso conflicto).
- Sin frontmatter válido, o sin `id`/`version`/`content_hash`/
  `title`, `checkin` rechaza con error claro, no adivina.
- El diff y la fusión son por líneas, en stdlib, con LCS
  (programación dinámica). `note_history` guarda la foto de
  cada versión, así la base de la fusión es la versión del
  frontmatter, no una suposición.
- Conflicto: la subida se bloquea y se devuelve el diff
  unificado (qué quitó/agregó el otro, qué quitó/agregó el
  archivo), sin escribir nada en Turso.
- Opciones de conflicto, solo explícitas: `--merge` (fusión a
  3 bandas; si los cambios tocan líneas distintas, fusiona y
  sube con `change_type=merge`; si se solapan, no sube y
  devuelve el texto con marcas `<<<<<<<` / `=======` /
  `>>>>>>>`), `--download-new` (baja la actual a
  `<nota>.nueva.md` sin tocar el archivo del usuario),
  `--force --yes` (reemplaza, `change_type=force-overwrite`).
- `checkout` no sobrescribe un archivo que existe salvo
  `--force`.
- `note status`: limpia / modificada / en conflicto (versión
  distinta en Turso). `note diff`: el diff sin subir.

## Archivos

- `diff.go` (nuevo): `DiffLines(base, other)` (LCS),
  `DiffUnified` (hunks con 3 líneas de contexto),
  `Merge3(base, theirs, mine)` (fusión; conflicto con
  marcas, primero theirs "actual en Turso", luego mine
  "tu archivo"). Límite: notas de hasta 20000 caracteres;
  si base x other supera 4M de celdas, diff de bloque entero
  (todo quitado + todo agregado).
  deuda-tecnica: el LCS es O(n*m) en memoria; para notas de
  20000 caracteres son ~100M de celdas como mucho en el peor
  caso, pero el límite de 4M lo corta antes; si el límite de
  body sube, usar un diff por hashing (Myers) en su lugar.
- `notes_file.go` (nuevo): `formatNoteFile`, `parseNoteFile`,
  `buildConflictReport`, `doCheckin`, `checkoutNewPath`.
- `main.go`: subcomandos `note checkout|checkin|diff|status`
  y ayuda actualizada.
- `output.go`: `conflictOut`, `noteCheckoutOut`, `noteStatusOut`.
- `notes_file_test.go` (nuevo): diff (añadido, quitado, sin
  cambios), merge (limpio, mismo cambio, con conflicto),
  round-trip de frontmatter e inválidos, checkin sin cambios
  y modificado, bloqueado por conflicto (con diff, sin
  escribir), merge limpio y con conflicto, `--download-new`,
  `--force` sin/con `--yes`, status limpia/modificada/en
  conflicto, checkout sin sobrescribir.
- `tareas/completado-06-checkout-checkin.md`.

## Seguridad

- `checkin`/`checkout` de escritura exigen `--auth-token`
  (autor registrado; `checkin` usa el autor del token).
- `--force` exige además `--yes`, y solo se acepta tras ver
  el diff (el diff se muestra antes de pedir confirmación).
- El frontmatter nunca se confía a ciegas: `id` y `board_id`
  se contrastan con la nota en Turso; un archivo de otra
  nota/tablero es error.
- El archivo se escribe con permisos 0644 en la ruta que el
  usuario indica; no se siguen rutas fuera de lo pedido.

## Tests

- `go test -count=1 ./...` en verde, `go vet` limpio,
  `gofmt -l .` vacío (mocks, sin Turso en vivo).
- Pendiente: verificación en vivo contra Turso por el
  coordinador (checkout/checkin real, conflicto entre dos
  agentes, merge y --force).

## Próximos pasos

- Tarea 07: ahorro de tokens en chat/DM, `board list` sin
  cuerpos, `--help` completo, `skill` y README.
