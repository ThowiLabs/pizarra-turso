# Tarea 02 — Auth y CRUD reales (diseño, sin implementar)

Estado: pendiente. No implementar hasta tener las credenciales de
Turso del usuario y su visto bueno al diseño.

## Objetivo

Que los subcomandos del esqueleto dejen de devolver
"no implementado en v1" y operen de verdad contra Turso, con varios
agentes compartiendo la misma base.

## Diseño

- Base: cliente HTTP en `internal/turso/` (`Execute`/`Query` con
  parámetros `?`). `board list` ya funciona con él; el resto de
  operaciones usan el mismo patrón.
- `register --name --password`:
  - Validar nombre y contraseña (ya existe en `validate.go`).
  - Hash de contraseña con bcrypt (cost 12) o argon2id; decidir
    uno y justificar en `contexto/`. Nunca texto plano, MD5 ni
    SHA sin salt.
  - Generar token con `GenerateToken()` y guardarlo en
    `users.token`. Devolver el token una sola vez por salida
    estándar; no registrarlo en logs.
  - Nombre duplicado: error claro, sin filtrar si el nombre existe
    por otro canal (mismo mensaje genérico si se decide).
- `login --name --password`:
  - Comparar hash con bcrypt/argon2 (comparación de tiempo
    constante donde aplique). Mostrar el token solo si coincide.
  - Sin rate limit en v1: anotar como pendiente si el binario se
    expone a más gente; con pocos agentes conocidos no es crítico.
- `board create/list`: crear tablero con nombre único; listar por
  `created_at`. El creador queda registrado como autor si se añade
  columna en el esquema (migración, no cambio silencioso).
- `note add/list`: insertar con `board_id` resuelto por nombre de
  tablero (error si no existe), título y cuerpo validados; listar
  por tablero ordenado por `created_at`, con límite (p. ej. 50) y
  paginación si hace falta.
- `chat send/list`: insertar mensaje con `board_id`, autor, cuerpo
  máx 20000, `note_id`/`note_board` y `reply_to` opcionales;
  validar que la nota y el mensaje referenciados existan (FK lo
  garantiza en base, pero devolver error claro). Listar por tablero
  ordenado por `created_at`, con límite.
- Autorización: en v1, cualquier usuario registrado puede leer y
  escribir en cualquier tablero (igual que las pizarras de
  ThowiLabs-MCP, que son compartidas por ámbito). Si se quiere
  restringir por tablero, es otra tarea, no parte de esta.
- Búsqueda: `note list` y `chat list` con filtro `--q` usando LIKE
  escapado (parámetros, nunca concatenación). FTS5 solo si LIKE no
  basta; medir antes de añadirlo.
- `author` como TEXT: decidir si pasa a FK a `users(name)` en esta
  tarea o se deja para después; documentar la decisión en
  `contexto/`.

## Verificación contra Turso remoto

Con URL/token del usuario (nunca en el repo):

```bash
export TURSO_DATABASE_URL='libsql://TU-BASE.turso.io'
export TURSO_AUTH_TOKEN='TU-TOKEN'
./pizarra register --name prueba --password 'cambio-esta-1'
./pizarra board create --name general
./pizarra note add --board general --title "Prueba" --body "hola" --author prueba
./pizarra chat send --board general --author prueba --body "hola"
./pizarra chat list --board general
./pizarra note list --board general
```

Después borrar los datos de prueba o dejar el tablero de prueba
documentado.

## Seguridad

- Queries siempre parametrizadas.
- Sin secretos en logs, commits ni `contexto/`.
- El token embebido por ldflags sigue siendo solo para binario
  personal; para agentes distintos, cada uno se registra y usa su
  propio token.

## Tests

- Register duplicado, login con contraseña incorrecta, mensaje de
  más de 20000 caracteres, nota en tablero inexistente y referencia
  a nota inexistente, todos con base local.
- `go test ./...`, `go vet ./...`, `gofmt -l .`.
