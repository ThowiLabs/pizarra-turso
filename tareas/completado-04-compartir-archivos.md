# Tarea 04 — Compartir archivos con fallback, --help completo, skill y Telegram

Estado: completado 2026-12-04.

## Alcance

- `share upload <ruta> [--provider X] [--no-encrypt] [--password P]`:
  archivo suelto o carpeta → zip (stdlib) → cifrado AES-GCM con
  contraseña generada (32 caracteres alfanuméricos, crypto/rand).
  Subida con fallback entre providers; el CLI esconde la URL real:
  el agente solo pasa el código. Registro en Turso (tabla `shares`).
  Sin Turso configurado funciona en modo standalone y avisa que no
  se guardó el registro.
- `share download --id <code> [--out dir] [--password P]`,
  `share download --url <url> [--provider X] [--password P]`,
  `share list`, `share info --id`, `share delete --id`.
  Verificación sha256 del blob descargado antes de descifrar.
- Providers (orden): temp.sh, tmpfiles.org, onlyfiles.com, 0x0.st,
  catbox.moe, litterbox.catbox.moe, pixeldrain (solo con API key),
  gofile solo con --provider gofile y solo para humano (sin descarga
  por CLI). Cada intento fallido queda en `attempted` y se prueba el
  siguiente. --provider fuerza uno solo, sin fallback.
- `--help` completo: todos los comandos documentados, también
  `help`, `-h`, sin argumentos y `<comando> --help`.
- `skill [--out skill-pizarra.md]`: genera el skill, sin secretos
  ni valores reales, solo placeholders.
- Telegram: token de bot y chat id por ldflags / env / flags;
  notifica al terminar `share upload` y `share download` (éxito),
  best-effort, sin la contraseña en el mensaje.
- Tests: roundtrip zip+cifrar+descifrar+descomprimir, fallback,
  parseo /dl/, descarga temp.sh por POST, ayuda completa, skill
  sin secretos. Prueba en vivo con archivo pequeño.

## Verificación

```bash
export PATH="$HOME/.local/go/bin:$PATH"
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/pizarra-turso .
```

## Resultado

- Tests: `CGO_ENABLED=0 go test -count=1 ./...` en verde,
  `go vet` y `gofmt -l .` limpios.
- Prueba en vivo 2026-12-04: temp.sh, tmpfiles.org y
  onlyfiles.com suben y descargan con bytes idénticos;
  0x0.st HTTP 503 (subidas desactivadas), catbox/litterbox EOF,
  pixeldrain sin key pide API key, gofile sube (solo humano).
- Workflow: YAML válido (python yaml.safe_load), `go build`
  con `-X main.version=v0.0.0-test` funciona; al pushear a
  main creará el tag v0.1.0 (no hay tags) y el Release.
- Sin push. Commits 5b375aa y 6a79a85 (tarea 03) siguen locales.
