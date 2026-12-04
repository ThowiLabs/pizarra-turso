# Tarea 03 — Borrados por id con confirmación y --auth-token

Estado: en proceso 2026-12-04 (código, tests y docs
terminados; limpieza en vivo pendiente de credenciales).
Objetivo: añadir borrados para notas, tableros, mensajes,
DMs y usuarios, y con ellos limpiar los datos de la
prueba en vivo del 2026-12-04 (usuarios test-ejec-a id 3
y test-ejec-b id 4, tablero test-ejec-board2 id 2, nota
id 2, mensajes 3 y 4, DM 2).

## Alcance

- `note delete --id <id> --yes`: borra la nota; las
  referencias en mensajes y DMs se anulan (note_id NULL),
  el chat se mantiene. Exige --auth-token.
- `board delete --id <id> --yes`: borra en cascada el
  tablero, sus notas y sus mensajes; las referencias a
  sus notas en mensajes globales se anulan. Exige
  --auth-token.
- `chat delete --id <id> --yes`: borra el mensaje; las
  respuestas quedan con reply_to NULL. Exige --auth-token.
- `dm delete --id <id> --yes`: solo un participante.
  Exige --auth-token.
- `user delete --id <id> --yes` (o --name): solo uno
  mismo; borra también sus DMs y secretos. Exige
  --auth-token.
- Sin --yes no se borra nada; borrar algo inexistente
  es error claro ("... no existe"). JSON:
  {"deleted": true, "id": ...}.
- Tests mock para todos los borrados y para los casos
  de error; docs en contexto/004 y README.

## Verificación

```bash
export PATH="$HOME/.local/go/bin:$PATH"
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/pizarra-turso .
```

## Limpieza en vivo (con los nuevos comandos) — PENDIENTE

Bloqueada: al reconstruir el binario, las credenciales
temporales no estaban en el entorno y el build quedó sin
ellas, sobrescribiendo la única copia del binario que
las llevaba embebidas. No hay otra copia (el zip no
incluye bin/). Hace falta que se pasen de nuevo las
credenciales temporales y reconstruir con -ldflags desde
env, sin escribir los valores. Orden cuando se pueda:
DM 2, mensajes 4 y 3, nota 2, tablero 2, usuarios 3 y 4
por auto-borrado. Verificación posterior: board list
"sin tableros", chat list --all [], note list del tablero
borrado falla, dm inbox vacío, login de ambos usuarios
de prueba falla. Base vacía.
