//go:build windows

package desktop

import (
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
	"golang.org/x/sys/windows/registry"
)

func (a *app) dark() bool {
	if a.s.Theme == "dark" {
		return true
	}
	if a.s.Theme != "system" {
		return false
	}
	key, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer key.Close()
	v, _, e := key.GetIntegerValue("AppsUseLightTheme")
	return e == nil && v == 0
}

// colors paints one neutral surface behind everything, white (or the dark
// equivalent) behind text fields, and a single hairline above the status bar.
// No region gets a tint of its own.
func (a *app) colors(root walk.Window) {
	dark := a.dark()
	surface, field, line, ink := walk.RGB(243, 243, 243), walk.RGB(255, 255, 255), walk.RGB(222, 222, 222), walk.RGB(32, 32, 32)
	if dark {
		surface, field, line, ink = walk.RGB(32, 32, 32), walk.RGB(43, 43, 43), walk.RGB(62, 62, 62), walk.RGB(238, 238, 238)
	}
	brushes := []*walk.SolidColorBrush{}
	for _, color := range []walk.Color{surface, field, line} {
		brush, err := walk.NewSolidColorBrush(color)
		if err != nil {
			for _, created := range brushes {
				created.Dispose()
			}
			return
		}
		brushes = append(brushes, brush)
	}
	root.Disposing().Attach(func() {
		for _, brush := range brushes {
			brush.Dispose()
		}
	})
	var visit func(walk.Window)
	visit = func(w walk.Window) {
		switch control := w.(type) {
		case *walk.MainWindow:
			control.SetBackground(brushes[0])
		case *walk.Dialog:
			control.SetBackground(brushes[0])
		case *walk.Composite:
			if w.Name() == "hairline" {
				control.SetBackground(brushes[2])
			} else {
				control.SetBackground(brushes[0])
			}
		case *walk.ScrollView:
			control.SetBackground(brushes[0])
		case *walk.Label:
			control.SetBackground(brushes[0])
			control.SetTextColor(ink)
		case *walk.CheckBox:
			if !dark {
				control.SetBackground(brushes[0])
			}
		case *walk.RadioButton:
			if !dark {
				control.SetBackground(brushes[0])
			}
		case *walk.TextEdit:
			control.SetBackground(brushes[1])
			control.SetTextColor(ink)
		}
		if c, ok := w.(walk.Container); ok {
			for i := 0; i < c.Children().Len(); i++ {
				visit(c.Children().At(i))
			}
		}
	}
	visit(root)
}

// runDialog shows a modal dialog. ready runs after the controls exist and
// before the dialog is shown, for state the declaration cannot express.
func (a *app) runDialog(spec d.Dialog, ready ...func()) (int, error) {
	if spec.Font.Family == "" {
		spec.Font = d.Font{Family: "Microsoft YaHei UI", PointSize: int(a.s.FontSize)}
	}
	if err := spec.Create(a.window); err != nil {
		return 0, err
	}
	dialog := *spec.AssignTo
	a.colors(dialog)
	for _, fn := range ready {
		fn()
	}
	return dialog.Run(), nil
}
