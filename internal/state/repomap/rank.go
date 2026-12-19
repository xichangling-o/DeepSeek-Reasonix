package repomap

import (
	"sort"
	"strings"
)

// rank runs the PageRank-style iteration over the module graph (D.5):
// damping 0.85, at most 20 rounds, early stop when the largest score move
// drops below 1e-6. Node weight is 1 + log2(1 + exports); edges merge to
// weight 1. Ties break by path depth, then by UTF-8 byte order, so the same
// graph always ranks the same.
func rank(m *Map) map[string]float64 {
	nodes := make([]string, 0, len(m.Modules))
	weights := map[string]float64{}
	for _, mod := range m.Modules {
		nodes = append(nodes, mod.Path)
		weights[mod.Path] = 1 + log2(1+float64(len(mod.Exports)))
	}
	sort.Strings(nodes)

	out := map[string][]string{} // from -> tos
	in := map[string]int{}       // to -> count
	for _, e := range m.Edges {
		if e.Kind != "imports" {
			continue
		}
		if _, ok := weights[e.From]; !ok {
			continue
		}
		if _, ok := weights[e.To]; !ok {
			continue
		}
		dup := false
		for _, to := range out[e.From] {
			if to == e.To {
				dup = true
				break
			}
		}
		if !dup {
			out[e.From] = append(out[e.From], e.To)
			in[e.To]++
		}
	}

	const (
		damping = 0.85
		rounds  = 20
		epsilon = 1e-6
	)
	n := float64(len(nodes))
	if n == 0 {
		return map[string]float64{}
	}
	score := map[string]float64{}
	for _, node := range nodes {
		score[node] = 1.0 / n
	}
	for round := 0; round < rounds; round++ {
		next := map[string]float64{}
		dangling := 0.0
		for _, node := range nodes {
			if len(out[node]) == 0 {
				dangling += score[node]
			}
		}
		for _, node := range nodes {
			next[node] = (1-damping)/n + damping*dangling/n
		}
		for _, from := range nodes {
			tos := out[from]
			if len(tos) == 0 {
				continue
			}
			share := damping * score[from] / float64(len(tos))
			for _, to := range tos {
				next[to] += share
			}
		}
		moved := 0.0
		for _, node := range nodes {
			if d := next[node] - score[node]; d < 0 {
				moved -= d
			} else {
				moved += d
			}
		}
		score = next
		if moved < epsilon {
			break
		}
	}
	return score
}

func log2(v float64) float64 {
	// A tiny fixed-point log2 keeps the rendering independent from any math
	// library's rounding, so two builds agree byte for byte.
	if v <= 1 {
		return 0
	}
	intPart := 0
	for v >= 2 {
		v /= 2
		intPart++
	}
	// 4 bits of fraction, enough to order modules and stable by construction.
	frac := 0.0
	step := 0.5
	for i := 0; i < 4; i++ {
		v *= v
		if v >= 2 {
			v /= 2
			frac += step
		}
		step /= 2
	}
	return float64(intPart) + frac
}

// depthOf counts the path's slashes: the shallower module wins a rank tie.
func depthOf(path string) int {
	return strings.Count(path, "/")
}

// Ranked lists the modules by rank, ties broken by depth then path. The
// order feeds Render's budget truncation.
func Ranked(m *Map) []Module {
	score := rank(m)
	out := append([]Module(nil), m.Modules...)
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := score[out[i].Path], score[out[j].Path]
		if si != sj {
			return si > sj // rank descending
		}
		di, dj := depthOf(out[i].Path), depthOf(out[j].Path)
		if di != dj {
			return di < dj
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// Render draws the map into the stable text segment injected before history.
// The budget is tokens; when the budget cuts the list, the render says so
// (truncated: true) — a shortened map must not look complete. Field order is
// fixed, lines carry no trailing spaces, and separators are always "/", so an
// unchanged repository renders byte-identically (D.7).
func Render(m *Map, budgetTokens int) string {
	if budgetTokens <= 0 {
		budgetTokens = 4096
	}
	var b strings.Builder
	b.WriteString("## Repository map\n")
	ordered := Ranked(m)

	// Reserve for the header and the degraded line before spending the budget
	// on modules, so the trailer always fits.
	reserved := 16
	if len(m.Degraded) > 0 {
		reserved += 32
	}
	used := reserved
	shown := 0
	for i, mod := range ordered {
		line := renderModule(i+1, mod, m)
		cost := tokenEstimate(line)
		if used+cost > budgetTokens && shown > 0 {
			break
		}
		// Always show at least one module even under a tiny budget.
		used += cost
		shown++
	}
	budgetCut := shown < len(ordered)
	truncated := m.Truncated || budgetCut

	b.WriteString("root: ")
	b.WriteString(filepathSlash(m.Root))
	b.WriteString("  modules: ")
	b.WriteString(itoa(len(m.Modules)))
	if truncated {
		b.WriteString("  truncated: true")
	} else {
		b.WriteString("  truncated: false")
	}
	b.WriteString("\n")
	for i := 0; i < shown; i++ {
		b.WriteString(renderModule(i+1, ordered[i], m))
		b.WriteString("\n")
	}
	if len(m.Degraded) > 0 {
		b.WriteString("degraded: ")
		b.WriteString(strings.Join(sortedCopy(m.Degraded), ", "))
		b.WriteString("\n")
	}
	return b.String()
}

func renderModule(n int, mod Module, m *Map) string {
	var b strings.Builder
	b.WriteString(itoa(n))
	b.WriteString(". ")
	b.WriteString(mod.Path)
	b.WriteString(" (")
	b.WriteString(mod.Language)
	b.WriteString(", ")
	b.WriteString(itoa(mod.Files))
	b.WriteString(" files)")
	if len(mod.Exports) > 0 {
		b.WriteString(" exports: ")
		b.WriteString(strings.Join(mod.Exports, ", "))
	}
	if len(mod.Deps) > 0 {
		b.WriteString("\n   deps: ")
		b.WriteString(strings.Join(mod.Deps, ", "))
	}
	if tests := testsFor(m, mod.Path); len(tests) > 0 {
		b.WriteString("\n   tests: ")
		b.WriteString(strings.Join(tests, ", "))
	}
	return b.String()
}

func testsFor(m *Map, path string) []string {
	var out []string
	for _, e := range m.Edges {
		if e.Kind == "tests" && e.To == path {
			out = append(out, e.From)
		}
	}
	return sortedCopy(out)
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// tokenEstimate counts words as tokens: the render's own budget unit, stable
// and text-dependent.
func tokenEstimate(s string) int {
	return len(strings.Fields(s)) + strings.Count(s, "\n")
}

func filepathSlash(p string) string {
	return strings.ReplaceAll(p, "\\", "/")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// QueryImpact answers what hangs on a path: its module's dependents,
// dependencies and covering tests. A path the map does not know answers with
// empty lists — an honest absence, not a guess.
func QueryImpact(m *Map, path string) Impact {
	mod := moduleOf(m.Root, path)
	out := Impact{Path: path}
	for _, e := range m.Edges {
		switch {
		case e.To == mod && e.Kind == "imports":
			out.Dependents = append(out.Dependents, e.From)
		case e.From == mod && e.Kind == "imports":
			out.Dependencies = append(out.Dependencies, e.To)
		case e.To == mod && e.Kind == "tests":
			out.Tests = append(out.Tests, e.From)
		}
	}
	out.Dependents = sortedCopy(out.Dependents)
	out.Dependencies = sortedCopy(out.Dependencies)
	out.Tests = sortedCopy(out.Tests)
	return out
}
