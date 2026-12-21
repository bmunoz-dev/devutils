package dockerui

import (
	"charm.land/bubbles/v2/key"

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
	}
}

// hint turns a binding into a help-bar entry.
func hint(b key.Binding) components.KeyHint {
	h := b.Help()
	return components.KeyHint{Key: h.Key, Label: h.Desc}
}

// shortHelp is the always-visible help bar for the current context.
func (k keyMap) shortHelp(onProject bool, t tab) []components.KeyHint {
	var hints []components.KeyHint
	if t == tabContainers {
		hints = append(hints, components.KeyHint{Key: "↑/↓", Label: "mover"})
		if onProject {
			hints = append(hints, components.KeyHint{Key: "enter", Label: "plegar"})
		}
	}
	return append(hints,
		components.KeyHint{Key: "tab", Label: "pestaña"},
		hint(k.Help),
		hint(k.Quit),
	)
}

// fullHelp lists every binding for the "?" overlay.
func (k keyMap) fullHelp() []key.Binding {
	return []key.Binding{
		k.Up, k.Down, k.Toggle, k.NextTab, k.PrevTab,
		k.Tab1, k.Tab2, k.Tab3, k.Help, k.Close, k.Quit,
	}
}
