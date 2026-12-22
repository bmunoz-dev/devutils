package dockerui

import (
	"charm.land/bubbles/v2/key"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// keyMap lists every key binding of the panel. Each binding carries its help
// text, so the help bar and the full help overlay are built from the same
// definitions the Update method matches against.
type keyMap struct {
	Up, Down    key.Binding
	Toggle      key.Binding // collapse / expand a project
	NextTab     key.Binding
	PrevTab     key.Binding
	Tab1, Tab2  key.Binding
	Tab3        key.Binding
	Help, Close key.Binding
	Menu        key.Binding // back to the root menu; disabled when there is none behind
	Quit        key.Binding

	// Container actions (containers tab, container row selected). Remove
	// also deletes the selected image in the images tab.
	Logs, Inspect, Shell key.Binding
	Restart, StopStart   key.Binding
	Remove               key.Binding

	// Compose project actions (containers tab, project header selected).
	ProjectUp, ProjectDown       key.Binding
	ProjectRestart, ProjectBuild key.Binding

	Pull    key.Binding // images tab: download an image
	Clean   key.Binding // cleanup tab: open the wizard
	Palette key.Binding // action palette

	// Inside the logs and inspect views.
	Back                  key.Binding
	PageUp, PageDown      key.Binding
	LogsPause, LogsFilter key.Binding
	LogsEnd, Reveal       key.Binding
}

// newKeyMap returns the default bindings with their Spanish help.
// fromMenu enables the key that goes back to the root menu.
func newKeyMap(fromMenu bool) keyMap {
	b := func(help, desc string, keys ...string) key.Binding {
		return key.NewBinding(key.WithKeys(keys...), key.WithHelp(help, desc))
	}
	menu := b("esc", "volver al menú", "esc")
	menu.SetEnabled(fromMenu) // a disabled binding matches no key
	return keyMap{
		Up:      b("↑/k", "subir", "up", "k"),
		Down:    b("↓/j", "bajar", "down", "j"),
		Toggle:  b("enter", "plegar/desplegar", "enter", "space"),
		NextTab: b("tab", "pestaña siguiente", "tab"),
		PrevTab: b("shift+tab", "pestaña anterior", "shift+tab"),
		Tab1:    b("1", "contenedores", "1"),
		Tab2:    b("2", "imágenes", "2"),
		Tab3:    b("3", "limpieza", "3"),
		Help:    b("?", "ayuda", "?"),
		Close:   b("esc", "cerrar", "esc"),
		Menu:    menu,
		Quit:    b("q", "salir", "q", "ctrl+c"),

		Logs:      b("l", "logs", "l"),
		Inspect:   b("i", "inspeccionar", "i"),
		Shell:     b("s", "shell", "s"),
		Restart:   b("r", "reiniciar", "r"),
		StopStart: b("x", "detener/iniciar", "x"),
		Remove:    b("D", "eliminar", "D"),

		ProjectUp:      b("u", "levantar proyecto", "u"),
		ProjectDown:    b("d", "bajar proyecto", "d"),
		ProjectRestart: b("R", "reiniciar proyecto", "R"),
		ProjectBuild:   b("b", "construir proyecto", "b"),

		Pull:    b("p", "descargar imagen", "p"),
		Clean:   b("enter", "asistente de limpieza", "enter"),
		Palette: b("/", "paleta de acciones", "/"),

		Back:       b("esc/q", "volver", "esc", "q"),
		PageUp:     b("pgup", "página arriba", "pgup"),
		PageDown:   b("pgdn", "página abajo", "pgdown"),
		LogsPause:  b("space", "pausar/seguir (logs)", "space"),
		LogsFilter: b("/", "filtrar (logs)", "/"),
		LogsEnd:    b("G", "ir al final (logs)", "G"),
		Reveal:     b("v", "mostrar/ocultar valor (inspección)", "v"),
	}
}

// hint turns a binding into a help-bar entry.
func hint(b key.Binding) components.KeyHint {
	h := b.Help()
	return components.KeyHint{Key: h.Key, Label: h.Desc}
}

// helpContext says what is selected or open, which decides the hints.
type helpContext struct {
	tab       tab
	onProject bool            // a project header that can be folded is selected
	project   *docker.Project // a Compose project header is selected (may be down)
	container *docker.Container
	image     bool // an image row is selected (images tab)
	logs      bool // logs view open
	filtering bool // logs filter box open
	inspect   bool // inspect view open
	confirm   bool // confirmation open
	form      bool // a wizard or prompt form open
	palette   bool // action palette open
}

// shortHelp is the always-visible help bar for the current context.
func (k keyMap) shortHelp(c helpContext) []components.KeyHint {
	h := func(key, label string) components.KeyHint { return components.KeyHint{Key: key, Label: label} }
	switch {
	case c.confirm:
		return []components.KeyHint{h("s/n", "responder"), h("ctrl+c", "salir")}
	case c.palette:
		return []components.KeyHint{h("↑/↓", "mover"), h("enter", "elegir"), h("esc", "cerrar")}
	case c.form:
		return []components.KeyHint{h("enter", "seguir"), h("shift+tab", "atrás"), h("esc", "cancelar")}
	case c.filtering:
		return []components.KeyHint{h("enter", "aplicar"), h("esc", "limpiar")}
	case c.logs:
		return []components.KeyHint{h("↑/↓", "desplazar"), h("space", "pausa"), h("/", "filtrar"),
			h("G", "final"), h("esc", "volver")}
	case c.inspect:
		return []components.KeyHint{h("↑/↓", "variable"), h("v", "mostrar valor"), h("esc", "volver")}
	}
	var hints []components.KeyHint
	switch c.tab {
	case tabContainers:
		hints = append(hints, h("↑/↓", "mover"))
		if c.onProject {
			hints = append(hints, h("enter", "plegar"))
		}
		if pr := c.project; pr != nil {
			// A project that is down has no containers: it can only go up.
			hints = append(hints, h("u", "levantar"))
			if pr.State != docker.ProjectDown {
				hints = append(hints, h("d", "bajar"), h("R", "reiniciar"), h("b", "construir"))
			}
		}
		if ct := c.container; ct != nil {
			toggle := "iniciar"
			if ct.State == docker.StateRunning {
				toggle = "detener"
			}
			hints = append(hints, hint(k.Logs), h("i", "inspeccionar"), hint(k.Shell),
				hint(k.Restart), h("x", toggle), hint(k.Remove))
		}
	case tabImages:
		hints = append(hints, h("↑/↓", "mover"))
		if c.image {
			hints = append(hints, hint(k.Remove))
		}
		hints = append(hints, h("p", "descargar"))
	case tabCleanup:
		hints = append(hints, h("enter", "asistente"))
	}
	hints = append(hints, h("/", "acciones"), h("tab", "pestaña"), hint(k.Help))
	if k.Menu.Enabled() {
		hints = append(hints, h("esc", "menú"))
	}
	return append(hints, hint(k.Quit))
}

// fullHelp lists every binding for the "?" overlay.
func (k keyMap) fullHelp() []key.Binding {
	all := []key.Binding{
		k.Up, k.Down, k.Toggle, k.NextTab, k.PrevTab,
		k.Tab1, k.Tab2, k.Tab3,
		k.Logs, k.Inspect, k.Shell, k.Restart, k.StopStart, k.Remove,
		k.ProjectUp, k.ProjectDown, k.ProjectRestart, k.ProjectBuild,
		k.Pull, k.Clean, k.Palette,
		k.LogsPause, k.LogsFilter, k.LogsEnd, k.Reveal, k.Back,
		k.Help, k.Close,
	}
	if k.Menu.Enabled() {
		all = append(all, k.Menu)
	}
	return append(all, k.Quit)
}
