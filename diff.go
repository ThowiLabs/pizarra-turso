// Diff y fusión a 3 bandas por líneas, solo stdlib (tarea 06).
//
// DiffLines calcula un diff entre dos textos por líneas con LCS
// (programación dinámica). Merge3 fusiona theirs y mine sobre
// una base común: si tocan líneas distintas, fusiona; si se
// solapan, devuelve el texto con marcas de conflicto y
// hasConflict=true, sin adivinar. Para notas de hasta 20000
// caracteres el LCS es barato; por encima de 4M de celdas se
// usa un diff de bloque entero (todo quitado + todo agregado),
// documentado como deuda-tecnica.

package main

import (
	"fmt"
	"strings"
)

// DiffLine es una línea del diff: ' ' igual, '-' quitada, '+'
// agregada.
type DiffLine struct {
	Op   byte
	Text string
}

// DiffLines devuelve el diff entre base y other, por líneas.
func DiffLines(base, other []string) []DiffLine {
	if len(base) == 0 && len(other) == 0 {
		return nil
	}
	if len(base)*len(other) > 4000000 {
		// Bloque entero: todo lo viejo quitado, todo lo nuevo agregado.
		out := make([]DiffLine, 0, len(base)+len(other))
		for _, l := range base {
			out = append(out, DiffLine{Op: '-', Text: l})
		}
		for _, l := range other {
			out = append(out, DiffLine{Op: '+', Text: l})
		}
		return out
	}
	// LCS por DP: tabla (len(base)+1) x (len(other)+1).
	m, n := len(base), len(other)
	dp := make([][]int32, m+1)
	for i := range dp {
		dp[i] = make([]int32, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if base[i] == other[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var out []DiffLine
	i, j := 0, 0
	for i < m && j < n {
		if base[i] == other[j] {
			out = append(out, DiffLine{Op: ' ', Text: base[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			out = append(out, DiffLine{Op: '-', Text: base[i]})
			i++
		} else {
			out = append(out, DiffLine{Op: '+', Text: other[j]})
			j++
		}
	}
	for ; i < m; i++ {
		out = append(out, DiffLine{Op: '-', Text: base[i]})
	}
	for ; j < n; j++ {
		out = append(out, DiffLine{Op: '+', Text: other[j]})
	}
	return out
}

// splitLines divide un texto en líneas sin el salto final
// (un texto vacío son 0 líneas, no 1 línea vacía).
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// DiffUnified renderiza DiffLines en formato diff unificado, con
// 3 líneas de contexto por hunk y cabeceras @@ -a,b +c,d @@.
// Sin cambios, devuelve "".
func DiffUnified(base, other []string) string {
	diff := DiffLines(base, other)
	changed := false
	for _, d := range diff {
		if d.Op != ' ' {
			changed = true
			break
		}
	}
	if !changed {
		return ""
	}
	const ctx = 3
	// Índices de líneas con cambio, ampliados con contexto.
	mark := make([]bool, len(diff))
	for i, d := range diff {
		if d.Op == ' ' {
			continue
		}
		for k := i - ctx; k <= i+ctx; k++ {
			if k >= 0 && k < len(diff) {
				mark[k] = true
			}
		}
	}
	var b strings.Builder
	baseLine, otherLine := 1, 1 // nº de línea 1-based antes del hunk
	i := 0
	for i < len(diff) {
		if !mark[i] {
			// Avanzar contadores por las líneas sin mostrar.
			if diff[i].Op != '+' {
				baseLine++
			}
			if diff[i].Op != '-' {
				otherLine++
			}
			i++
			continue
		}
		// Inicio del hunk: contar sus líneas.
		start := i
		baseStart, otherStart := baseLine, otherLine
		baseCount, otherCount := 0, 0
		for i < len(diff) && mark[i] {
			switch diff[i].Op {
			case ' ':
				baseCount++
				otherCount++
				baseLine++
				otherLine++
			case '-':
				baseCount++
				baseLine++
			case '+':
				otherCount++
				otherLine++
			}
			i++
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", baseStart, baseCount, otherStart, otherCount)
		for _, d := range diff[start:i] {
			b.WriteByte(d.Op)
			b.WriteString(d.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// changeChunk es un cambio de un diff: reemplaza base[start:end]
// por lines (vacío = borrado, start==end = inserción).
type changeChunk struct {
	start, end int
	lines      []string
}

// diffChunks convierte un DiffLines en chunks de cambio sobre base.
func diffChunks(base, other []string) []changeChunk {
	diff := DiffLines(base, other)
	var chunks []changeChunk
	baseIdx := 0
	i := 0
	for i < len(diff) {
		if diff[i].Op == ' ' {
			baseIdx++
			i++
			continue
		}
		start := baseIdx
		var lines []string
		for i < len(diff) && diff[i].Op != ' ' {
			if diff[i].Op == '-' {
				baseIdx++
			} else {
				lines = append(lines, diff[i].Text)
			}
			i++
		}
		chunks = append(chunks, changeChunk{start: start, end: baseIdx, lines: lines})
	}
	return chunks
}

func chunksEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Merge3 fusiona theirs y mine sobre base, por líneas.
// Devuelve el texto fusionado y hasConflict. Si los cambios de
// ambos lados tocan el mismo rango de base con contenido
// distinto, ese rango sale con marcas <<<<<<< / ======= / >>>>>>>:
// primero theirs ("actual en Turso"), luego mine ("tu archivo").
// Los cambios que no se solapan se fusionan sin conflicto.
func Merge3(base, theirs, mine []string) (merged []string, hasConflict bool) {
	theirsChunks := diffChunks(base, theirs)
	mineChunks := diffChunks(base, mine)
	ti, mi := 0, 0
	pos := 0 // índice en base ya emitido
	emit := func(upto int) {
		for pos < upto && pos < len(base) {
			merged = append(merged, base[pos])
			pos++
		}
	}
	for ti < len(theirsChunks) || mi < len(mineChunks) {
		var tc, mc *changeChunk
		if ti < len(theirsChunks) {
			tc = &theirsChunks[ti]
		}
		if mi < len(mineChunks) {
			mc = &mineChunks[mi]
		}
		switch {
		case mc == nil:
			emit(tc.start)
			merged = append(merged, tc.lines...)
			pos = tc.end
			ti++
		case tc == nil:
			emit(mc.start)
			merged = append(merged, mc.lines...)
			pos = mc.end
			mi++
		case tc.start < mc.start && tc.end <= mc.start:
			// Solo theirs, antes del cambio de mine.
			emit(tc.start)
			merged = append(merged, tc.lines...)
			pos = tc.end
			ti++
		case mc.start < tc.start && mc.end <= tc.start:
			// Solo mine, antes del cambio de theirs.
			emit(mc.start)
			merged = append(merged, mc.lines...)
			pos = mc.end
			mi++
		default:
			// Los dos tocan el mismo rango (o se solapan): si el
			// resultado es el mismo, no hay conflicto.
			if chunksEqual(tc.lines, mc.lines) {
				start := tc.start
				if mc.start < start {
					start = mc.start
				}
				end := tc.end
				if mc.end > end {
					end = mc.end
				}
				emit(start)
				merged = append(merged, tc.lines...)
				pos = end
				ti++
				mi++
				continue
			}
			// Conflicto: emitir base hasta el inicio común y las
			// marcas con ambas versiones.
			start := tc.start
			if mc.start < start {
				start = mc.start
			}
			end := tc.end
			if mc.end > end {
				end = mc.end
			}
			emit(start)
			hasConflict = true
			merged = append(merged, "<<<<<<< actual en Turso")
			merged = append(merged, tc.lines...)
			merged = append(merged, "=======")
			merged = append(merged, mc.lines...)
			merged = append(merged, ">>>>>>> tu archivo")
			pos = end
			ti++
			mi++
		}
	}
	emit(len(base))
	return merged, hasConflict
}
