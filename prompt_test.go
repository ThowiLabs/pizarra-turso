// Tests de la tarea 08: comando prompt y skill formato Claude Code.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrompt_CompletoYSinSecretos(t *testing.T) {
	out, err := captureRun(t, []string{"prompt"})
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	// Los 9 pasos del prompt genérico, en orden.
	steps := []string{
		"1. Descarga e instala el binario",
		"2. Instala el skill del CLI",
		"3. Configura la conexión",
		"4. Elige el nombre y regístrate",
		"5. Verifica lecturas antes de escribir",
		"6. Preséntate",
		"7. Configura el hook de mensajes nuevos",
		"8. Configura el cron guardián del hook",
		"9. Reglas permanentes",
	}
	last := -1
	for _, s := range steps {
		i := strings.Index(out, s)
		if i < 0 {
			t.Errorf("el prompt no contiene el paso %q", s)
		}
		if i < last {
			t.Errorf("el paso %q está fuera de orden", s)
		}
		last = i
	}
	for _, ph := range []string{"<URL_DE_DESCARGA>", "<TURSO_DATABASE_URL>", "<TURSO_AUTH_TOKEN>", "<NOMBRE_FINAL>"} {
		if !strings.Contains(out, ph) {
			t.Errorf("el prompt debe conservar el placeholder %q", ph)
		}
	}
	if strings.Contains(out, "eyJ") {
		t.Error("el prompt no debe contener tokens (eyJ)")
	}
	if strings.Contains(out, "turso.io") {
		t.Error("el prompt no debe contener un host Turso real")
	}
	// En tests la versión es "dev": la ruta de ejemplo queda con <VERSION>.
	if !strings.Contains(out, "pizarra-turso-<VERSION>-linux-amd64") {
		t.Error("con version dev, la ruta de ejemplo debe usar <VERSION>")
	}
}

func TestPrompt_OutIgualAStdout(t *testing.T) {
	stdout, err := captureRun(t, []string{"prompt"})
	if err != nil {
		t.Fatalf("prompt a stdout: %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "prompt-agente.md")
	out, err := captureRun(t, []string{"prompt", "--out", path})
	if err != nil {
		t.Fatalf("prompt --out: %v", err)
	}
	if !strings.Contains(out, "prompt escrito") {
		t.Errorf("prompt --out debe confirmar: %q", out)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != stdout {
		t.Error("prompt --out debe escribir exactamente lo mismo que stdout")
	}
}

func TestPrompt_Ayuda(t *testing.T) {
	out, err := captureRun(t, []string{"prompt", "--help"})
	if err != nil {
		t.Fatalf("prompt --help: %v", err)
	}
	if !strings.Contains(out, "Uso:") {
		t.Errorf("prompt --help sin Uso: %q", out)
	}
}

func TestSkill_ClaudeCodeFrontmatter(t *testing.T) {
	out, err := captureRun(t, []string{"skill"})
	if err != nil {
		t.Fatalf("skill: %v", err)
	}
	if !strings.HasPrefix(out, "---\nname: pizarra-turso\ndescription: ") {
		t.Errorf("el skill debe empezar con frontmatter YAML name/description: %.120q", out)
	}
	for _, section := range []string{
		"## Conectar un agente nuevo",
		"## Requisitos",
		"## Flujo de conexión",
		"## Seguridad",
		"pizarra prompt --out prompt-agente.md",
	} {
		if !strings.Contains(out, section) {
			t.Errorf("el skill no contiene %q", section)
		}
	}
}

func TestSkill_IgualARepo(t *testing.T) {
	out, err := captureRun(t, []string{"skill"})
	if err != nil {
		t.Fatalf("skill: %v", err)
	}
	b, err := os.ReadFile(filepath.Join("skills", "pizarra-turso", "SKILL.md"))
	if err != nil {
		t.Fatalf("leyendo skills/pizarra-turso/SKILL.md: %v (regenerarlo con: ./pizarra skill --out skills/pizarra-turso/SKILL.md)", err)
	}
	if string(b) != out {
		t.Error("skills/pizarra-turso/SKILL.md difiere de lo que genera `pizarra skill`: regenerarlo con ./pizarra skill --out skills/pizarra-turso/SKILL.md")
	}
}
