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
	Quit        key.Binding

	// Container actions (containers tab, container row selected).
	Logs, Inspect, Shell key.Binding
	Restart, StopStart   key.Binding
	Remove               key.Binding

	// Inside the logs and inspect views.
	Back                  key.Binding
	PageUp, PageDown      key.Binding
	LogsPause, LogsFilter key.Binding
	LogsEnd, Reveal       key.Binding
}

// newKeyMap returns the default bindings with their Spanish help.
func newKeyMap() keyMap {
	b := func(help, desc string, keys ...string) key.Binding {
		return key.NewBinding(key.WithKeys(keys...), key.WithHelp(help, desc))
	}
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
		Quit:    b("q", "salir", "q", "ctrl+c"),

		Logs:      b("l", "logs", "l"),
		Inspect:   b("i", "inspeccionar", "i"),
		Shell:     b("s", "shell", "s"),
		Restart:   b("r", "reiniciar", "r"),
		StopStart: b("x", "detener/iniciar", "x"),
		Remove:    b("D", "eliminar", "D"),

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
	onProject bool // a project header that can be folded is selected
	container *docker.Container
	logs      bool // logs view open
	filtering bool // logs filter box open
	inspect   bool // inspect view open
	confirm   bool // confirmation open
}

// shortHelp is the always-visible help bar for the current context.
func (k keyMap) shortHelp(c helpContext) []components.KeyHint {
	h := func(key, label string) components.KeyHint { return components.KeyHint{Key: key, Label: label} }
	switch {
	case c.confirm:
		return []components.KeyHint{h("s/n", "responder"), h("ctrl+c", "salir")}
	case c.filtering:
		return []components.KeyHint{h("enter", "aplicar"), h("esc", "limpiar")}
	case c.logs:
		return []components.KeyHint{h("↑/↓", "desplazar"), h("space", "pausa"), h("/", "filtrar"),
			h("G", "final"), h("esc", "volver")}
	case c.inspect:
		return []components.KeyHint{h("↑/↓", "variable"), h("v", "mostrar valor"), h("esc", "volver")}
	}
	var hints []components.KeyHint
	if c.tab == tabContainers {
		hints = append(hints, h("↑/↓", "mover"))
		if c.onProject {
			hints = append(hints, h("enter", "plegar"))
		}
		if ct := c.container; ct != nil {
			toggle := "iniciar"
			if ct.State == docker.StateRunning {
				toggle = "detener"
			}
			hints = append(hints, hint(k.Logs), h("i", "inspeccionar"), hint(k.Shell),
				hint(k.Restart), h("x", toggle), hint(k.Remove))
		}
	}
	return append(hints, h("tab", "pestaña"), hint(k.Help), hint(k.Quit))
}

// fullHelp lists every binding for the "?" overlay.
func (k keyMap) fullHelp() []key.Binding {
	return []key.Binding{
		k.Up, k.Down, k.Toggle, k.NextTab, k.PrevTab,
		k.Tab1, k.Tab2, k.Tab3,
		k.Logs, k.Inspect, k.Shell, k.Restart, k.StopStart, k.Remove,
		k.LogsPause, k.LogsFilter, k.LogsEnd, k.Reveal, k.Back,
		k.Help, k.Close, k.Quit,
	}
}
