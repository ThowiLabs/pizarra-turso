# 009 — Prompt de agente en el binario y skill formato Claude Code (tarea 08)

Fecha: 2026-12-04
Estado: completado

## Objetivo

Que un agente nuevo se conecte solo a la pizarra: el prompt
genérico de conexión va compilado en el binario (`pizarra
prompt`) y la skill vive en el repo en formato Claude Code,
en un solo archivo (`skills/pizarra-turso/SKILL.md`).

## Decisiones

- `pizarra prompt [--out prompt-agente.md]`: imprime el
  prompt completo del archivo del usuario, tal cual salvo
  la ruta de ejemplo del binario, que usa la versión
  compilada (con version "dev" queda <VERSION>). El texto
  vive en prompt.go como constante, no se lee de disco en
  runtime. Solo placeholders, sin valores reales.
- Skill formato Claude Code, un solo archivo: frontmatter
  YAML con name y description (una línea, con cuándo
  usarla), cuerpo en Markdown. Sin skill.yaml aparte:
  Claude Code no lo exige; SKILL.md solo es la skill
  completa, y el formato anterior estilo Lilith-Code
  (name/description en el cuerpo) queda sustituido.
- Una sola fuente: la constante skillText en skill.go
  genera `pizarra skill` y también el archivo del repo
  (se genera con el propio binario). El test
  TestSkill_IgualARepo comprueba que no divergen.
- El skill no pega el prompt completo dos veces: lleva
  los 9 pasos resumidos pero operativos (Flujo de
  conexión), una sección Seguridad y una sección "Conectar
  un agente nuevo" que apunta a `pizarra prompt`.
- README: solo una fila en la tabla de comandos y una
  línea sobre skills/ y el comando prompt.

## Archivos

- prompt.go (nuevo: constante del prompt, agentPrompt,
  cmdPrompt), prompt_test.go (nuevo), skill.go
  (frontmatter + secciones nuevas), main.go (caso prompt,
  ayuda), skills/pizarra-turso/SKILL.md (nuevo, generado
  con el binario), README.md, share_test.go (ayuda lista
  prompt), contexto/009, tareas/completado-08.

## Pendientes

- Push a main (sin orden del usuario): calculará v0.1.2.
- Verificación en vivo contra Turso de las tareas 05-07
  (coordinador, con credenciales).
- Token de bot de Telegram + chat id para el aviso.
