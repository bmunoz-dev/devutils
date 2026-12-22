package dockerui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/output"
)

// This file holds the cleanup tab: what the safe default cleanup would
// free, per category. The wizard that actually cleans is in wizards.go.

// cleanupState is the data of the cleanup tab.
type cleanupState struct {
	gen     uint64 // last plan request handed out
	loading bool
	loaded  bool
	err     error
	plan    docker.CleanPlan   // the safe default plan
	named   []docker.CleanItem // unused named volumes (never in the default)

	// wizardPending opens the wizard once the plan arrives (the palette's
	// "Limpieza" can be chosen before the tab ever loaded).
	wizardPending bool

	running bool // a confirmed cleanup is deleting things
}

// loadCleanup computes the default plan in a command. One BuildCleanPlan
// call that also lists the named volumes gives both the tab's totals and
// the volumes the wizard may offer; the named ones are then split off.
func (p *Panel) loadCleanup() tea.Cmd {
	p.clean.gen++
	p.clean.loading = true
	gen, ctx, svc := p.clean.gen, p.ctx, p.deps.Svc
	return func() tea.Msg {
		plan, err := docker.BuildCleanPlan(ctx, svc, docker.CleanOptions{NamedVolumes: true})
		if err != nil {
			return cleanupLoadedMsg{gen: gen, err: err}
		}
		var named []docker.CleanItem
		for _, it := range plan.Items {
			if it.Category == docker.CleanNamedVolumes {
				named = append(named, it)
			}
		}
		safe := map[docker.CleanCategory]bool{}
		for _, c := range safeCategories {
			safe[c] = true
		}
		return cleanupLoadedMsg{gen: gen, plan: onlyCategories(plan, safe), named: named}
	}
}

// onCleanupLoaded stores a fresh plan; an answer to an older request is
// ignored.
func (p *Panel) onCleanupLoaded(msg cleanupLoadedMsg) tea.Cmd {
	if msg.gen != p.clean.gen {
		return nil
	}
	c := &p.clean
	c.loading, c.loaded, c.err = false, true, msg.err
	if msg.err == nil {
		c.plan, c.named = msg.plan, msg.named
	}
	if c.wizardPending {
		c.wizardPending = false
		if msg.err != nil {
			p.status = status{text: "No se pudo preparar la limpieza: " + msg.err.Error(), err: true}
			return nil
		}
		return p.openCleanupWizard()
	}
	return nil
}

// onCleanupKey handles the keys of the cleanup tab.
func (p *Panel) onCleanupKey(k tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(k, p.keys.Clean):
		return p.openCleanupWizard()
	case k.String() == "esc" && p.wizard != nil:
		// Only reachable while the plan for the choices is being built:
		// the other steps have a form or a confirmation with its own esc.
		p.cancelCleanup()
	}
	return nil
}

// cleanupBody renders the tab: per-category totals of the safe plan.
func (p *Panel) cleanupBody() []string {
	t, c := p.theme, p.clean
	lines := []string{t.Title.Render("Limpieza segura") + "  " + t.Muted.Render("lo que se borra por defecto"), ""}
	switch {
	case c.err != nil:
		lines = append(lines, t.Danger.Render("No se pudo calcular la limpieza: "+c.err.Error()))
	case !c.loaded:
		lines = append(lines, t.Dim.Render("Calculando…"))
	default:
		for _, ct := range categoryTotals(c.plan) {
			count, size := "", sizeText(ct.size)
			switch ct.category {
			case docker.CleanNetworks:
				size = "sin tamaño" // pruned by the engine: neither listed nor measured
			case docker.CleanBuildCache:
				// A single pseudo-item: only the size means something.
			default:
				count = fmt.Sprint(len(ct.items))
				if ct.size == 0 {
					size = "" // stopped containers have no known size
				}
			}
			lines = append(lines, fmt.Sprintf("  %-24s %5s  %s", docker.CategoryLabel(ct.category), count, size))
		}
		lines = append(lines, "", t.Title.Render("  Total ~"+sizeText(c.plan.TotalSize)))
		if n := len(c.named); n > 0 {
			lines = append(lines, "", t.Warn.Render(fmt.Sprintf(
				"  Hay %d volumen(es) con nombre sin uso: solo se borran si los eliges.", n)))
		}
		lines = append(lines, "", t.Muted.Render("  enter abre el asistente: eliges qué limpiar, revisas el resumen y confirmas."))
	}

	h := p.bodyHeight()
	out := make([]string, h)
	for i := range out {
		if i < len(lines) {
			out[i] = padRight(lines[i], p.width)
		}
	}
	return out
}

// ---- plan helpers ----

// onlyCategories keeps the categories in keep (and their items) and
// recomputes the total.
func onlyCategories(plan docker.CleanPlan, keep map[docker.CleanCategory]bool) docker.CleanPlan {
	out := docker.CleanPlan{}
	for _, c := range plan.Categories {
		if keep[c] {
			out.Categories = append(out.Categories, c)
		}
	}
	for _, it := range plan.Items {
		if keep[it.Category] {
			out.Items = append(out.Items, it)
			out.TotalSize += it.Size
		}
	}
	return out
}

// hasCategory reports whether the plan includes category c.
func hasCategory(plan docker.CleanPlan, c docker.CleanCategory) bool {
	for _, x := range plan.Categories {
		if x == c {
			return true
		}
	}
	return false
}

// categoryTotal is one category of a plan with its items and their size.
type categoryTotal struct {
	category docker.CleanCategory
	items    []docker.CleanItem
	size     int64
}

// categoryTotals groups the plan's items by category, in the plan's order.
func categoryTotals(plan docker.CleanPlan) []categoryTotal {
	out := make([]categoryTotal, len(plan.Categories))
	for i, c := range plan.Categories {
		out[i].category = c
		for _, it := range plan.Items {
			if it.Category == c {
				out[i].items = append(out[i].items, it)
				out[i].size += it.Size
			}
		}
	}
	return out
}

// sizeText formats a byte count (sizes in plans are never negative).
func sizeText(n int64) string { return output.Bytes(uint64(max(n, 0))) }

// itemName is how an item is listed: untagged images are named by their ID,
// which is shortened like `docker images` does.
func itemName(it docker.CleanItem) string {
	name := it.Name
	if id, ok := strings.CutPrefix(name, "sha256:"); ok && len(id) > 12 {
		name = id[:12]
	}
	if it.Size > 0 && it.Category != docker.CleanBuildCache {
		name += "  " + sizeText(it.Size)
	}
	return name
}
