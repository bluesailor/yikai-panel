//go:build windows

package desktop

import (
	"os"

	"github.com/lxn/walk"
	"github.com/lxn/win"
)

func panelIcon(size int) (*walk.Icon, error) {
	if exe, err := os.Executable(); err == nil {
		if icon, err := walk.NewIconExtractedFromFileWithSize(exe, 0, size); err == nil {
			return icon, nil
		}
	}
	return walk.NewIconFromSysDLLWithSize("shell32", 0, size)
}

func (a *app) showWindow() {
	if a.window.IsDisposed() {
		return
	}
	a.window.Show()
	if win.IsIconic(a.window.Handle()) {
		win.ShowWindow(a.window.Handle(), win.SW_RESTORE)
	}
	a.window.BringToTop()
	win.SetForegroundWindow(a.window.Handle())
}

func (a *app) installTray() (func(), error) {
	icon, err := panelIcon(16)
	if err != nil {
		return nil, err
	}
	tray, err := walk.NewNotifyIcon(a.window)
	if err != nil {
		icon.Dispose()
		return nil, err
	}
	dispose := func() {
		_ = tray.Dispose()
		icon.Dispose()
	}
	if err = tray.SetIcon(icon); err != nil {
		dispose()
		return nil, err
	}
	if err = tray.SetToolTip(a.t("title")); err != nil {
		dispose()
		return nil, err
	}
	if err = tray.SetVisible(true); err != nil {
		dispose()
		return nil, err
	}
	tray.MouseUp().Attach(func(_, _ int, button walk.MouseButton) {
		if button == walk.LeftButton {
			a.showWindow()
		}
	})
	open := walk.NewAction()
	_ = open.SetText(a.t("openPanel"))
	open.Triggered().Attach(a.showWindow)
	_ = tray.ContextMenu().Actions().Add(open)
	exit := walk.NewAction()
	_ = exit.SetText(a.t("exit"))
	exit.Triggered().Attach(func() {
		if !a.busy {
			a.exit = true
			a.window.Close()
		}
	})
	_ = tray.ContextMenu().Actions().Add(exit)
	a.tray = tray
	return dispose, nil
}
