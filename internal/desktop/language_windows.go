//go:build windows

package desktop

import (
	"github.com/lxn/walk"
	"github.com/lxn/win"
)

// Update only application captions; project names, paths, search text and logs
// are user content and must survive a language change verbatim.
func (a *app) applyLanguage() {
	translations := map[string]string{}
	for key, variants := range words {
		for _, text := range variants {
			translations[text] = a.t(key)
		}
	}
	translate := func(text string) string {
		if translated, ok := translations[text]; ok {
			return translated
		}
		return text
	}
	var visit func(walk.Window)
	visit = func(w walk.Window) {
		if w == a.heading || w == a.url || w == a.status || w == a.detail || w == a.log {
			return
		}
		switch control := w.(type) {
		case *walk.Label:
			_ = control.SetText(translate(control.Text()))
		case *walk.PushButton:
			_ = control.SetText(translate(control.Text()))
		case *walk.CheckBox:
			_ = control.SetText(translate(control.Text()))
		}
		if container, ok := w.(walk.Container); ok {
			for i := 0; i < container.Children().Len(); i++ {
				visit(container.Children().At(i))
			}
		}
	}
	var menu func(*walk.Menu)
	menu = func(m *walk.Menu) {
		if m == nil {
			return
		}
		for i := 0; i < m.Actions().Len(); i++ {
			action := m.Actions().At(i)
			_ = action.SetText(translate(action.Text()))
			menu(action.Menu())
		}
	}
	menu(a.window.Menu())
	for i := range a.serviceStatus {
		menu(a.serviceStatus[i].button.ContextMenu())
	}
	visit(a.window)
	win.DrawMenuBar(a.window.Handle())
	if a.tray != nil {
		menu(a.tray.ContextMenu())
		_ = a.tray.SetToolTip(a.t("title"))
	}
	_ = a.window.SetTitle(a.t("title"))
	_ = a.search.SetCueBanner(a.t("search"))
	a.selectSite()
	a.updateStatus(a.r.Status())
}
