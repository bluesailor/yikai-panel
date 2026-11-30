//go:build windows

package desktop

import (
	"fmt"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

var footerServices = [...]string{"web", "mysql80", "mysql57", "dbpage", "php", engine.TransferService}

type statusBadge struct {
	group  *walk.Composite
	dot    *walk.Label
	text   *walk.Label
	button *walk.PushButton
}

func (s *statusBadge) widget(actions ...d.MenuItem) d.Composite {
	dot := d.Label{AssignTo: &s.dot, Text: "○", Alignment: d.AlignHNearVCenter, MinSize: d.Size{Width: 12}}
	var caption d.Widget = d.Label{AssignTo: &s.text, Alignment: d.AlignHNearVCenter}
	if len(actions) > 0 {
		// Open Walk's native context menu on a standard button click as well
		// as on right-click. The button also works with keyboard navigation.
		showMenu := func() {
			handle := s.button.Handle()
			win.SendMessage(handle, win.WM_CONTEXTMENU, uintptr(handle), ^uintptr(0))
		}
		dot.OnMouseUp = func(_, _ int, button walk.MouseButton) {
			if button == walk.LeftButton {
				showMenu()
			}
		}
		caption = d.PushButton{AssignTo: &s.button, Alignment: d.AlignHNearVCenter,
			MinSize: d.Size{Height: 25}, ContextMenuItems: actions, OnClicked: showMenu}
	}
	return d.Composite{AssignTo: &s.group, Alignment: d.AlignHNearVCenter, Layout: d.HBox{MarginsZero: true, Spacing: 5},
		Children: []d.Widget{dot, caption}}
}

func (a *app) statusText(running bool) string {
	if running {
		return a.tr("运行中", "Running", "稼働中")
	}
	return a.tr("未运行", "Stopped", "停止中")
}

func (a *app) paintBadge(s *statusBadge, caption string, running bool) {
	green, gray := walk.RGB(0, 112, 60), walk.RGB(103, 103, 103)
	if a.darkMode {
		green, gray = walk.RGB(97, 210, 138), walk.RGB(166, 166, 166)
	}
	color, glyph := gray, "○"
	if running {
		color, glyph = green, "●"
	}
	var control interface {
		Text() string
		SetText(string) error
		SetToolTipText(string) error
	} = s.text
	text := caption
	if s.button != nil {
		control = s.button
		text += "  ▾"
	}
	if s.dot.Text() == glyph && control.Text() == text {
		return
	}
	_ = s.dot.SetText(glyph)
	s.dot.SetTextColor(color)
	_ = control.SetText(text)
	tooltip := a.statusText(running)
	if caption != tooltip {
		tooltip = caption + " · " + tooltip
	}
	_ = s.dot.SetToolTipText(tooltip)
	_ = control.SetToolTipText(tooltip)
}

func (a *app) updateProjectStatus(site *settings.Site) {
	a.projectStatus.group.SetVisible(site != nil)
	if site == nil {
		return
	}
	running := a.projectRunning(site)
	a.paintBadge(&a.projectStatus, a.statusText(running), running)
}

func (a *app) projectRunning(site *settings.Site) bool {
	running := site.Enabled && a.r.OwnsPort(site.HTTPPort)
	if running && site.UsesPHP() && settings.OneOf(site.Database, "mysql80", "mysql57") {
		running = a.r.ServiceListening(site.Database, a.s.DatabasePort(site.Database))
	}
	if running && site.UsesPHP() {
		running = false
		pool := engine.PoolID(site)
		for slot, port := range a.s.PHPPools[pool] {
			if a.r.ServiceListening(fmt.Sprintf("php-pool-%s#%d", pool, slot), port) {
				running = true
				break
			}
		}
	}
	return running
}

func (a *app) updateStatus() {
	for i, service := range []struct {
		key  string
		port int
	}{
		{a.s.WebServer, a.s.DBManagerPort},
		{"mysql80", a.s.MySQL80Port},
		{"mysql57", a.s.MySQL57Port},
		{"php-db", a.s.DBFastCGIPort},
	} {
		a.paintBadge(&a.serviceStatus[i], a.serviceLabel(service.key), a.r.ServiceListening(service.key, service.port))
	}
	php := 0
	for pool, ports := range a.s.PHPPools {
		for slot, port := range ports {
			if a.r.ServiceListening(fmt.Sprintf("php-pool-%s#%d", pool, slot), port) {
				php++
			}
		}
	}
	a.paintBadge(&a.serviceStatus[4], fmt.Sprintf(a.tr("项目 PHP：%d", "Project PHP: %d", "プロジェクト PHP：%d"), php), php > 0)
	transfer := false
	if a.r.Alive(engine.TransferService) {
		if options, err := a.r.TransferOptions(); err == nil {
			transfer = a.r.TransferListening(options)
		}
	}
	a.paintBadge(&a.serviceStatus[5], "SFTP / FTPS / FTP", transfer)
}
