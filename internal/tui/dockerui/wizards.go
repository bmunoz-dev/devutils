package dockerui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/output"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file holds the forms the panel shows over its body (built with huh)
// and the cleanup wizard, the longest of them.
//
// A huh.Form is itself a Bubble Tea model. To embed it, the panel forwards
// it every key while it is open and every message it does not know (huh
// talks to itself through private "next field" / "next group" messages),
// stores the *huh.Form that Update returns, and checks form.State: once it
// is huh.StateCompleted the form is closed and its onSubmit runs.

// formView is an open form. esc cancels it (onCancel), whatever the step.
type formView struct {
	title    string
	form     *huh.Form
	onSubmit func() tea.Cmd
	onCancel func()
}

// formWidth is the widest a form gets, so options stay readable.
const formWidth = 72

// openForm shows f over the body and starts it.
func (p *Panel) openForm(title string, f *huh.Form, onSubmit func() tea.Cmd, onCancel func()) tea.Cmd {
	f = f.WithTheme(huhTheme(p.theme)).
		WithShowHelp(false).   // huh's help is in English; the help bar has ours
		WithAccessible(false). // huh turns it on with TERM=dumb; it only applies to Form.Run
		WithWidth(max(min(p.width-4, formWidth), 20))
	p.form = &formView{title: title, form: f, onSubmit: onSubmit, onCancel: onCancel}
	return f.Init()
}

// onFormKey handles a key while a form is open.
func (p *Panel) onFormKey(k tea.KeyPressMsg) tea.Cmd {
	if k.String() == "esc" {
		fv := p.form
		p.form = nil
		if fv.onCancel != nil {
			fv.onCancel()
		}
		return nil
	}
	return p.updateForm(k)
}

// updateForm passes msg to the open form and, when that completes it,
// closes the form and runs its onSubmit.
func (p *Panel) updateForm(msg tea.Msg) tea.Cmd {
	fv := p.form
	m, cmd := fv.form.Update(msg)
	if f, ok := m.(*huh.Form); ok {
		fv.form = f
	}
	if fv.form.State != huh.StateCompleted {
		return cmd
	}
	p.form = nil // before onSubmit, which may open the next form
	return tea.Batch(cmd, fv.onSubmit())
}

// formLines renders the open form in the body area, under its title.
func (p *Panel) formLines() []string {
	h := p.bodyHeight()
	view := append([]string{p.theme.Title.Render(p.form.title), ""},
		strings.Split(p.form.form.View(), "\n")...)
	lines := make([]string, h)
	for i := range lines {
		if i < len(view) {
			lines[i] = "  " + ansi.Truncate(view[i], max(p.width-2, 0), "…")
		}
	}
	return lines
}

// multiSelectHeight is the height for a multi-select with n options: its
// title, a one-line description, the options and a spare line, but never
// more than the body has room for (the options scroll then). huh needs it
// explicitly: without it the list is sized before the title is counted.
func (p *Panel) multiSelectHeight(n int) int {
	return max(min(n+4, p.bodyHeight()-2), 4)
}

// huhTheme adapts the panel's theme to huh, so forms follow the same colors
// (or none, with NO_COLOR).
func huhTheme(t tui.Theme) huh.Theme {
	return huh.ThemeFunc(func(isDark bool) *huh.Styles {
		s := huh.ThemeBase(isDark)
		f := &s.Focused
		f.Base = f.Base.BorderForeground(t.Accent.GetForeground())
		f.Title = t.Title
		f.Description = t.Muted
		f.ErrorIndicator = t.Danger.SetString(" *")
		f.ErrorMessage = t.Danger
		f.SelectSelector = t.Accent.SetString("> ")
		f.MultiSelectSelector = t.Accent.SetString("> ")
		f.SelectedOption = t.OK
		f.SelectedPrefix = t.OK.SetString("[•] ")
		f.UnselectedPrefix = t.Muted.SetString("[ ] ")
		f.FocusedButton = t.Selected.Padding(0, 2).MarginRight(1)
		f.BlurredButton = t.Muted.Padding(0, 2).MarginRight(1)
		f.TextInput.Prompt = t.Accent
		f.TextInput.Placeholder = t.Dim

		s.Blurred = s.Focused
		s.Blurred.Base = s.Blurred.Base.BorderStyle(lipgloss.HiddenBorder())
		s.Blurred.Title = t.Muted
		s.Blurred.MultiSelectSelector = lipgloss.NewStyle().SetString("  ")
		return s
	})
}

// ---- cleanup wizard ----

// wizardStep is where the cleanup wizard is.
type wizardStep int

const (
	stepCategories wizardStep = iota // choosing categories
	stepVolumes                      // choosing named volumes
	stepPlanning                     // building the plan for the choices
	stepConfirm                      // summary and confirmations
)

// wizardCategories are the categories offered in the first step, in order.
// Named volumes have their own step.
var wizardCategories = []docker.CleanCategory{
	docker.CleanContainers, docker.CleanDanglingImages, docker.CleanUnusedImages,
	docker.CleanNetworks, docker.CleanBuildCache, docker.CleanAnonymousVolumes,
}

// safeCategories is the default selection: what `devutils docker clean`
// removes without options. Everything in it is cheap to recreate.
var safeCategories = []docker.CleanCategory{
	docker.CleanContainers, docker.CleanDanglingImages, docker.CleanNetworks, docker.CleanBuildCache,
}

// categoryHelp adds a short explanation to the options that need one.
var categoryHelp = map[docker.CleanCategory]string{
	docker.CleanDanglingImages:   " (sin etiqueta, restos de builds)",
	docker.CleanUnusedImages:     " (todas las que ningún contenedor usa)",
	docker.CleanAnonymousVolumes: " (sin nombre y sin uso)",
}

// cleanupWizard holds the choices of the cleanup wizard. The two slices are
// bound to the huh multi-selects, which write the selection into them.
type cleanupWizard struct {
	step       wizardStep
	categories []docker.CleanCategory
	volumes    []string           // names of the named volumes picked
	named      []docker.CleanItem // free named volumes offered (with size)
}

// openCleanupWizard starts the wizard. It needs the free named volumes,
// which come with the cleanup tab's plan: if that is not ready yet, the
// wizard opens as soon as it arrives.
func (p *Panel) openCleanupWizard() tea.Cmd {
	if p.wizard != nil {
		return nil
	}
	if !p.clean.loaded || p.clean.loading || p.clean.err != nil {
		p.clean.wizardPending = true
		if p.clean.loading {
			return nil
		}
		return p.loadCleanup()
	}
	p.wizard = &cleanupWizard{
		categories: append([]docker.CleanCategory(nil), safeCategories...),
		named:      p.clean.named,
	}
	return p.askCategories()
}

// cancelCleanup closes the wizard at any step.
func (p *Panel) cancelCleanup() {
	p.wizard = nil
	p.status = status{text: "Limpieza cancelada"}
}

// askCategories is step 1: which categories to clean.
func (p *Panel) askCategories() tea.Cmd {
	w := p.wizard
	w.step = stepCategories
	opts := make([]huh.Option[docker.CleanCategory], len(wizardCategories))
	for i, c := range wizardCategories {
		opts[i] = huh.NewOption(docker.CategoryLabel(c)+categoryHelp[c], c)
	}
	field := huh.NewMultiSelect[docker.CleanCategory]().
		Title("¿Qué quieres limpiar?").
		Description("Lo marcado es lo seguro. x o espacio marca y desmarca.").
		Options(opts...).
		Value(&w.categories).
		Filterable(false).
		Height(p.multiSelectHeight(len(opts)))
	return p.openForm("Asistente de limpieza · categorías", huh.NewForm(huh.NewGroup(field)), p.askVolumes, p.cancelCleanup)
}

// askVolumes is step 2, only when some named volume is free: which of them
// to delete. None is preselected: they may hold databases.
func (p *Panel) askVolumes() tea.Cmd {
	w := p.wizard
	if len(w.named) == 0 {
		return p.buildWizardPlan()
	}
	w.step = stepVolumes
	opts := make([]huh.Option[string], len(w.named))
	for i, v := range w.named {
		opts[i] = huh.NewOption(fmt.Sprintf("%s (%s)", v.Name, sizeText(v.Size)), v.Name)
	}
	field := huh.NewMultiSelect[string]().
		Title("Volúmenes con nombre sin uso").
		Description("Pueden tener datos (bases de datos). Ninguno va marcado.").
		Options(opts...).
		Value(&w.volumes).
		Filterable(false).
		Height(p.multiSelectHeight(len(opts)))
	return p.openForm("Asistente de limpieza · volúmenes con nombre", huh.NewForm(huh.NewGroup(field)), p.buildWizardPlan, p.cancelCleanup)
}

// buildWizardPlan builds the plan for the choices, in a command.
func (p *Panel) buildWizardPlan() tea.Cmd {
	w := p.wizard
	keep := map[docker.CleanCategory]bool{}
	for _, c := range w.categories {
		keep[c] = true
	}
	if len(w.volumes) > 0 {
		keep[docker.CleanNamedVolumes] = true
	}
	if len(keep) == 0 {
		p.wizard = nil
		p.status = status{text: "No elegiste nada que limpiar"}
		return nil
	}
	w.step = stepPlanning
	p.status = status{text: "Preparando la limpieza…"}
	opts := docker.CleanOptions{
		Images:          keep[docker.CleanUnusedImages],
		Volumes:         keep[docker.CleanAnonymousVolumes],
		BuildCache:      keep[docker.CleanBuildCache],
		SelectedVolumes: w.volumes,
	}
	ctx, svc := p.ctx, p.deps.Svc
	return func() tea.Msg {
		plan, err := docker.BuildCleanPlan(ctx, svc, opts)
		// BuildCleanPlan always includes the safe categories; drop the ones
		// the user unchecked.
		return wizardPlanMsg{plan: onlyCategories(plan, keep), err: err}
	}
}

// onWizardPlan shows the summary of the plan and asks for confirmation.
func (p *Panel) onWizardPlan(msg wizardPlanMsg) {
	if p.wizard == nil || p.wizard.step != stepPlanning {
		return // cancelled meanwhile
	}
	switch {
	case msg.err != nil:
		p.wizard = nil
		p.status = status{text: "No se pudo preparar la limpieza: " + msg.err.Error(), err: true}
		return
	case len(msg.plan.Items) == 0 && !hasCategory(msg.plan, docker.CleanNetworks):
		p.wizard = nil
		p.status = status{text: "Nada que limpiar"}
		return
	}
	p.wizard.step = stepConfirm
	p.status = status{}
	plan := msg.plan
	p.modal = &modal{
		confirm: components.NewConfirm("¿Confirmas la limpieza?", planSummary(plan, p.bodyHeight()-confirmChrome), true),
		onYes:   func() tea.Cmd { return p.confirmNamedVolumes(plan) },
		onNo:    p.cancelCleanup,
	}
}

// confirmNamedVolumes asks a second time, listing each one, when the plan
// deletes named volumes; otherwise it runs the plan.
func (p *Panel) confirmNamedVolumes(plan docker.CleanPlan) tea.Cmd {
	var body []string
	for _, it := range plan.Items {
		if it.Category == docker.CleanNamedVolumes {
			body = append(body, fmt.Sprintf("  %s (%s)", it.Name, sizeText(it.Size)))
		}
	}
	if len(body) == 0 {
		return p.runCleanup(plan)
	}
	body = append([]string{"Los datos que contienen no se pueden recuperar:"}, body...)
	p.modal = &modal{
		confirm: components.NewConfirm("¿Eliminar definitivamente estos volúmenes con nombre?", body, true),
		onYes:   func() tea.Cmd { return p.runCleanup(plan) },
		onNo:    p.cancelCleanup,
	}
	return nil
}

// maxSummaryItems is how many items per category the summary lists.
const maxSummaryItems = 4

// confirmChrome is how many lines a Confirm box adds around its body
// (border, title, blank lines, buttons and key hint).
const confirmChrome = 7

// planSummary is the body of the final confirmation: "Se borrará:", the
// items per category and the total, in at most maxLines lines. Category
// lines and the total always show; items fill what is left (a few per
// category), so the box never grows past the screen and hides its buttons.
func planSummary(plan docker.CleanPlan, maxLines int) []string {
	totals := categoryTotals(plan)
	listed := func(ct categoryTotal) bool {
		return ct.category == docker.CleanNetworks || ct.category == docker.CleanBuildCache || len(ct.items) > 0
	}
	room := maxLines - 3 // "Se borrará:", blank line, total
	for _, ct := range totals {
		if listed(ct) {
			room--
		}
	}

	lines := []string{"Se borrará:"}
	for _, ct := range totals {
		label := docker.CategoryLabel(ct.category)
		switch {
		case !listed(ct):
			continue
		case ct.category == docker.CleanNetworks:
			lines = append(lines, "  "+label+" (sin tamaño)")
			continue
		case ct.category == docker.CleanBuildCache:
			lines = append(lines, fmt.Sprintf("  %s (%s)", label, sizeText(ct.size)))
			continue
		}
		header := fmt.Sprintf("  %s (%d", label, len(ct.items))
		if ct.size > 0 {
			header += ", " + sizeText(ct.size)
		}
		lines = append(lines, header+")")

		show := min(len(ct.items), maxSummaryItems)
		if show < len(ct.items) || show > room {
			show = max(min(show, room-1), 0) // keep a line for "… y N más"
		}
		for _, it := range ct.items[:show] {
			lines = append(lines, "    "+itemName(it))
		}
		room -= show
		if rest := len(ct.items) - show; rest > 0 && room > 0 {
			lines = append(lines, fmt.Sprintf("    … y %d más", rest))
			room--
		}
	}
	return append(lines, "", "Total ~"+sizeText(plan.TotalSize))
}

// runCleanup executes the plan in a command.
func (p *Panel) runCleanup(plan docker.CleanPlan) tea.Cmd {
	p.wizard = nil
	p.clean.running = true
	p.status = status{text: "Limpiando…"}
	ctx, svc := p.ctx, p.deps.Svc
	return func() tea.Msg {
		n, err := docker.ExecuteCleanPlan(ctx, svc, plan)
		return cleanDoneMsg{reclaimed: n, err: err}
	}
}

// onCleanDone reports the space freed (also when some step failed) and
// refreshes the cleanup tab and the containers.
func (p *Panel) onCleanDone(msg cleanDoneMsg) tea.Cmd {
	p.clean.running = false
	text := "✓ Liberados " + output.Bytes(msg.reclaimed)
	if msg.err != nil {
		// Joined errors come one per line; the status has one line.
		text += " · con errores: " + strings.ReplaceAll(msg.err.Error(), "\n", "; ")
	}
	p.status = status{text: text, err: msg.err != nil}
	return tea.Batch(p.loadCleanup(), p.reload())
}
