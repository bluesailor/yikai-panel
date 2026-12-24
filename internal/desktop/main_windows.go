//go:build windows

// Package desktop is the native Windows UI. All service work runs off the UI thread.
package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/bluesailor/yikai-panel/internal/version"
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

type app struct {
	window               *walk.MainWindow
	list                 *walk.TableView
	projectRows          projectListModel
	search               *walk.LineEdit
	stars                *walk.CheckBox
	heading, url, status *walk.Label
	projectStatus        statusBadge
	serviceStatus        [len(footerServices)]statusBadge
	serviceStrip         *walk.Composite
	darkMode             bool
	detail               *walk.TextEdit
	log                  *walk.TextEdit
	s                    *settings.Settings
	r                    *engine.Runtime
	visible              []*settings.Site
	busy                 bool
	tray                 *walk.NotifyIcon
	toolbar, sidebar     *walk.Composite
	actions              *walk.ScrollView
	actionColumns        int
	exit                 bool
}

const titleSuffix = " · Go " + version.Number

var words = map[string][3]string{
	"brand":            {"易开面板", "Yikai Panel", "Yikai Panel"},
	"installApp":       {"安装程序", "Install application", "アプリをインストール"},
	"backupProject":    {"备份此项目", "Back up this project", "プロジェクトをバックアップ"},
	"databaseSettings": {"MySQL 端口和密码", "MySQL port and password", "MySQL ポートとパスワード"},
	"pgDownload":       {"下载 PostgreSQL", "Download PostgreSQL", "PostgreSQL をダウンロード"},
	"pgInstaller":      {"Windows 安装程序（推荐）", "Windows installer (recommended)", "Windows インストーラー（推奨）"},
	"pgArchive":        {"ZIP 压缩包（需手动初始化）", "ZIP archive (manual setup)", "ZIP 版（手動初期化が必要）"},
	"pgGuide":          {"Windows 安装指南（英文）", "Windows installation guide", "Windows インストールガイド（英語）"},
	"web":              {"Web 服务器", "Web server", "Web サーバー"},
	"php":              {"项目 PHP", "Project PHP", "プロジェクト PHP"},
	"dbpage":           {"数据库页面", "Database page", "データベースページ"},
	"transferSettings": {"文件传输设置", "File transfer settings", "ファイル転送設定"},
	"openPanel":        {"打开面板", "Open panel", "パネルを開く"},
	"startService":     {"启动", "Start", "起動"}, "stopService": {"停止", "Stop", "停止"}, "restartService": {"重启", "Restart", "再起動"},
	"title": {"易开面板" + titleSuffix, version.Product + titleSuffix, version.Product + titleSuffix},
	"start": {"启动项目环境", "Start projects", "プロジェクト環境を起動"}, "stop": {"停止项目环境", "Stop projects", "プロジェクト環境を停止"}, "tools": {"工具", "Tools", "ツール"}, "config": {"配置", "Settings", "設定"}, "new": {"新建项目", "New project", "新規プロジェクト"}, "search": {"搜索项目", "Search projects", "プロジェクト検索"}, "stars": {"只看星标", "Starred only", "スターのみ"}, "open": {"打开网站", "Open website", "サイトを開く"}, "admin": {"打开后台", "Open admin", "管理画面"}, "database": {"管理数据库", "Database", "データベース"}, "folder": {"打开目录", "Open folder", "フォルダー"}, "startSite": {"启动此项目", "Start project", "プロジェクト起動"}, "stopSite": {"停止此项目", "Stop project", "プロジェクト停止"}, "edit": {"项目设置", "Project settings", "プロジェクト設定"}, "rewrite": {"伪静态配置", "Rewrite rules", "リライトルール"}, "remove": {"从列表移除", "Remove from list", "登録解除"}, "star": {"切换星标", "Toggle star", "スター切替"}, "ports": {"端口排查", "Port diagnostics", "ポート診断"}, "refresh": {"刷新状态", "Refresh status", "状態を更新"}, "scan": {"扫描目录添加项目", "Scan project folders", "フォルダーをスキャン"}, "hosts": {"同步域名 (hosts)", "Sync hosts", "hosts 同期"}, "https": {"HTTPS 证书", "HTTPS certificate", "HTTPS 証明書"}, "extensions": {"PHP 扩展", "PHP extensions", "PHP 拡張"}, "files": {"配置文件", "Configuration files", "設定ファイル"}, "update": {"检测项目更新", "Check site update", "更新を確認"}, "about": {"关于", "About", "情報"}, "exit": {"退出面板", "Exit panel", "パネル終了"}, "save": {"保存", "Save", "保存"}, "cancel": {"取消", "Cancel", "キャンセル"}, "empty": {"选择左侧项目，或新建项目。", "Select a project or create one.", "プロジェクトを選択してください。"}, "working": {"正在处理…", "Working…", "処理中…"}, "ready": {"就绪", "Ready", "準備完了"}, "error": {"操作失败", "Operation failed", "操作に失敗"}, "services": {"服务", "Services", "サービス"}, "logs": {"打开日志", "Open logs", "ログを開く"}, "sslTrust": {"信任本地根证书", "Trust local root CA", "ローカル CA を信頼"}, "install": {"完成 CMS 安装", "Install CMS", "CMS インストール"}, "resetAdmin": {"重置后台管理员", "Reset CMS admin", "CMS 管理者リセット"},
}

func (a *app) t(key string) string {
	v, ok := words[key]
	if !ok {
		return key
	}
	i := 0
	if a.s.Language == "en" {
		i = 1
	}
	if a.s.Language == "ja" {
		i = 2
	}
	return v[i]
}
func Run(s *settings.Settings, r *engine.Runtime) error {
	a := &app{s: s, r: r}
	a.darkMode = a.dark()
	r.Progress = func(text string) {
		if a.window != nil {
			a.window.Synchronize(func() {
				a.appendLog(text)
				if a.busy {
					_ = a.status.SetText(text)
				}
			})
		}
	}
	var language *walk.ComboBox
	shell := a.shell(&language)
	if err := shell.Create(); err != nil {
		return err
	}
	a.colors(a.window)
	a.placeActions()
	stopShow, err := platform.WatchInstanceShow(s.Root, func() {
		a.window.Synchronize(a.showWindow)
	})
	if err != nil {
		return err
	}
	defer stopShow()
	if s.WindowWidth != nil && s.WindowHeight != nil {
		_ = a.window.SetSize(walk.Size{Width: max(920, *s.WindowWidth), Height: max(660, *s.WindowHeight)})
	}
	if icon, err := panelIcon(32); err == nil {
		defer icon.Dispose()
		_ = a.window.SetIcon(icon)
	}
	a.window.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		if a.busy {
			*canceled = true
			return
		}
		a.saveWindowPlacement()
		if !a.exit && a.s.MinimizeToTray && a.tray != nil && a.tray.Visible() {
			*canceled = true
			a.window.Hide()
		}
	})
	if disposeTray, err := a.installTray(); err == nil {
		defer disposeTray()
	} else {
		a.appendLog("Could not add the notification area icon: " + err.Error())
	}
	a.refreshList("")
	a.updateStatus(a.r.Status())
	a.window.Show()
	if s.WindowMaximized {
		win.ShowWindow(a.window.Handle(), win.SW_SHOWMAXIMIZED)
	}
	stopStatus := make(chan struct{})
	defer close(stopStatus)
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopStatus:
				return
			case <-ticker.C:
				a.window.Synchronize(func() {
					if !a.window.IsDisposed() && a.window.Visible() && !a.busy {
						status := a.r.Status()
						a.updateStatus(status)
						a.updateProjectRows(status)
						a.updateProjectStatus(status, a.selected())
					}
				})
			}
		}
	}()
	a.window.Run()
	return nil
}

func (a *app) saveWindowPlacement() {
	var placement win.WINDOWPLACEMENT
	placement.Length = uint32(unsafe.Sizeof(placement))
	if !win.GetWindowPlacement(a.window.Handle(), &placement) || placement.ShowCmd == win.SW_SHOWMINIMIZED {
		return
	}
	rect := placement.RcNormalPosition
	width := a.window.IntTo96DPI(int(rect.Right - rect.Left))
	height := a.window.IntTo96DPI(int(rect.Bottom - rect.Top))
	maximized := placement.ShowCmd == win.SW_SHOWMAXIMIZED
	if err := a.r.Operation(func() error {
		a.s.WindowWidth, a.s.WindowHeight, a.s.WindowMaximized = &width, &height, maximized
		return a.s.Save()
	}); err != nil {
		a.appendLog("Could not save window placement: " + err.Error())
	}
}
func languageIndex(s string) int {
	if s == "en" {
		return 1
	}
	if s == "ja" {
		return 2
	}
	return 0
}
func (a *app) appendLog(text string) {
	if a.log == nil {
		return
	}
	old := a.log.Text()
	if len(old) > 24000 {
		old = old[len(old)-16000:]
	}
	_ = a.log.SetText(old + time.Now().Format("15:04:05") + "  " + strings.ReplaceAll(text, "\n", "\r\n") + "\r\n")
	a.log.SetTextSelection(len(a.log.Text()), len(a.log.Text()))
}
func (a *app) fail(err error) {
	if err != nil {
		a.appendLog(err.Error())
		walk.MsgBox(a.window, a.t("error"), err.Error(), walk.MsgBoxOK|walk.MsgBoxIconError)
	}
}
func (a *app) selected() *settings.Site {
	if a.list == nil {
		return nil
	}
	i := a.list.CurrentIndex()
	if i < 0 || i >= len(a.visible) {
		return nil
	}
	return a.visible[i]
}
func (a *app) withSite(fn func(*settings.Site)) {
	if !a.busy {
		if s := a.selected(); s != nil {
			fn(s)
		}
	}
}
func (a *app) siteWork(fn func(*settings.Site) error) {
	a.withSite(func(s *settings.Site) {
		id := s.ID
		a.work(func() error {
			site, err := a.s.Find(id)
			if err != nil {
				return err
			}
			return fn(site)
		})
	})
}
func (a *app) setBusy(busy bool) {
	a.busy = busy
	a.serviceStrip.SetVisible(!busy)
	a.status.SetVisible(busy)
	a.toolbar.SetEnabled(!busy)
	a.sidebar.SetEnabled(!busy)
	a.actions.SetEnabled(!busy)
	menu := a.window.Menu().Actions()
	for i := 0; i < menu.Len(); i++ {
		_ = menu.At(i).SetEnabled(!busy)
	}
}

func (a *app) work(fn func() error, after ...func()) {
	if a.busy {
		return
	}
	id := ""
	if s := a.selected(); s != nil {
		id = s.ID
	}
	a.setBusy(true)
	_ = a.status.SetText(a.t("working"))
	go func() {
		err := a.r.Operation(fn)
		a.window.Synchronize(func() {
			a.setBusy(false)
			a.refreshList(id)
			a.updateStatus(a.r.Status())
			a.fail(err)
			if err == nil {
				for _, done := range after {
					done()
				}
			}
		})
	}()
}
func (a *app) refreshList(id string) {
	if a.list == nil || a.busy {
		return
	}
	if id == "" {
		if s := a.selected(); s != nil {
			id = s.ID
		}
	}
	query := ""
	if a.search != nil {
		query = strings.ToLower(a.search.Text())
	}
	a.visible = nil
	status := a.r.Status()
	rows := []projectRow{}
	for _, s := range a.s.Sites {
		if a.stars != nil && a.stars.Checked() && !s.Starred {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(s.Title+" "+s.Domain), query) {
			continue
		}
		a.visible = append(a.visible, s)
		name := s.Title
		if name == "" {
			name = strings.TrimSuffix(s.Domain, ".localhost")
		}
		if s.Starred {
			name = "★ " + name
		}
		rows = append(rows, projectRow{name, s.Domain, a.statusText(status.ProjectRunning(s))})
	}
	a.projectRows.rows = rows
	a.projectRows.PublishRowsReset()
	index := 0
	for i, s := range a.visible {
		if s.ID == id {
			index = i
		}
	}
	if len(rows) > 0 {
		_ = a.list.SetCurrentIndex(index)
	}
	a.selectSite()
}
func (a *app) selectSite() {
	if a.busy {
		return
	}
	s := a.selected()
	a.updateProjectStatus(a.r.Status(), s)
	if s == nil {
		_ = a.heading.SetText(a.t("empty"))
		_ = a.url.SetText(" ")
		_ = a.detail.SetText(" ")
		return
	}
	title := s.Title
	if title == "" {
		title = s.Domain
	}
	_ = a.heading.SetText(title)
	_ = a.url.SetText(a.r.SiteURL(s))
	_ = a.detail.SetText(a.summary(s))
}
func (a *app) serviceMenu() []d.MenuItem {
	items := []d.MenuItem{}
	services := []string{"web", "php"}
	for _, v := range a.phpChoices() {
		services = append(services, "php"+v)
	}
	services = append(services, "mysql80", "mysql57", "dbpage")
	for _, key := range services {
		items = append(items, d.Menu{Text: a.serviceLabel(key), Items: a.serviceActions(key)})
	}
	return append(items, d.Separator{}, d.Action{Text: a.transferTitle(), OnTriggered: func() { a.fileTransfer(nil) }})
}

func (a *app) serviceActions(key string) []d.MenuItem {
	items := []d.MenuItem{}
	for _, action := range []string{"start", "stop", "restart"} {
		items = append(items, d.Action{Text: a.t(action + "Service"), OnTriggered: func() {
			a.work(func() error { return a.r.Service(context.Background(), key, action) })
		}})
	}
	if key == engine.TransferService {
		items = append(items, d.Separator{}, d.Action{Text: a.t("transferSettings"), OnTriggered: func() { a.fileTransfer(nil) }})
	}
	return items
}
func (a *app) showText(title, text string) { _, _, _ = a.textDialog(title, text, true) }
func (a *app) textDialog(title, text string, readOnly bool) (string, bool, error) {
	var dlg *walk.Dialog
	var edit *walk.TextEdit
	var ok, cancel *walk.PushButton
	var value string
	capture := func() { value = edit.Text() }
	result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: title, MinSize: d.Size{Width: 650, Height: 470}, Size: d.Size{Width: 850, Height: 620}, Layout: d.VBox{}, DefaultButton: &ok, CancelButton: &cancel, Children: []d.Widget{d.TextEdit{AssignTo: &edit, Text: strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n"), ReadOnly: readOnly, VScroll: true, HScroll: true, Font: d.Font{Family: a.s.CodeFont, PointSize: int(a.s.CodeFontSize)}}, d.Composite{Layout: d.HBox{}, Children: []d.Widget{d.HSpacer{}, d.PushButton{AssignTo: &ok, Text: a.t("save"), Visible: !readOnly, OnClicked: func() { capture(); dlg.Accept() }}, d.PushButton{AssignTo: &cancel, Text: a.t("cancel"), OnClicked: func() { dlg.Cancel() }}}}}})
	if edit == nil {
		return "", false, err
	}
	return value, result == walk.DlgCmdOK, err
}
func (a *app) chooseFolder(title string) string {
	fd := walk.FileDialog{Title: title, InitialDirPath: a.s.Root}
	ok, err := fd.ShowBrowseFolder(a.window)
	a.fail(err)
	if ok {
		return fd.FilePath
	}
	return ""
}
func (a *app) scan() {
	folder := a.chooseFolder(a.t("scan"))
	if folder == "" {
		return
	}
	a.work(func() error {
		result, err := a.r.Scan(context.Background(), folder, a.s.PHPDefault, true)
		if err == nil {
			a.r.Log(fmt.Sprintf("Scan: added=%d skipped=%d", len(result.Added), len(result.Skipped)))
		}
		return err
	})
}
func (a *app) remove() {
	a.withSite(func(s *settings.Site) {
		if walk.MsgBox(a.window, a.t("remove"), s.Domain+"\r\n\r\n"+s.Directory+"\r\n"+a.tr("文件和数据库会保留。", "Files and database will be preserved.", "ファイルとデータベースは保持されます。"), walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
			return
		}
		a.siteWork(func(site *settings.Site) error {
			if err := a.r.StopSite(context.Background(), site); err != nil {
				return err
			}
			for i, v := range a.s.Sites {
				if v.ID == site.ID {
					a.s.Sites = append(a.s.Sites[:i], a.s.Sites[i+1:]...)
					break
				}
			}
			if a.s.DefaultIPSiteID == site.ID {
				a.s.DefaultIPSiteID = ""
			}
			if err := a.s.Save(); err != nil {
				return err
			}
			if a.r.Alive(a.s.WebServer) {
				return a.r.Reload(context.Background())
			}
			return nil
		})
	})
}
func (a *app) rewrite() {
	a.withSite(func(s *settings.Site) {
		text := ""
		if s.RewriteRules != nil {
			text = *s.RewriteRules
		}
		value, ok, err := a.textDialog(a.t("rewrite")+" · "+s.Domain, text, false)
		a.fail(err)
		if ok {
			a.siteWork(func(site *settings.Site) error { return a.r.SaveRewrite(context.Background(), site, value) })
		}
	})
}
func (a *app) https() {
	a.withSite(func(s *settings.Site) {
		on := walk.MsgBox(a.window, a.t("https"), s.Domain+"\r\n"+a.tr("使用本地证书启用 HTTPS？\r\n是：启用 / 否：停用", "Enable HTTPS using local CA?\r\nYes: enable / No: disable", "ローカル CA で HTTPS を有効にしますか？\r\nはい：有効 / いいえ：無効"), walk.MsgBoxYesNoCancel|walk.MsgBoxIconQuestion)
		if on == walk.DlgCmdCancel {
			return
		}
		a.siteWork(func(site *settings.Site) error {
			return a.r.ConfigureHTTPS(context.Background(), site, on == walk.DlgCmdYes, "auto", "", "", false)
		})
	})
}
func (a *app) resetAdmin() {
	a.withSite(func(s *settings.Site) {
		if walk.MsgBox(a.window, a.t("resetAdmin"), s.Domain+"\r\n"+a.tr("恢复配置的管理员账号、清除锁定并关闭其两步验证？", "Restore configured admin account, clear lockouts and disable its two-factor authentication?", "設定済みの管理者アカウントを復元し、ロックを解除して二要素認証を無効にしますか？"), walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) == walk.DlgCmdYes {
			a.siteWork(func(site *settings.Site) error { return a.r.ResetCMSAdmin(context.Background(), site) })
		}
	})
}
func (a *app) configFile() {
	path := a.chooseConfig()
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		b = nil
		err = nil
	}
	a.fail(err)
	if err != nil {
		return
	}
	text, ok, err := a.textDialog(a.t("files")+" · "+filepath.Base(path), string(b), false)
	a.fail(err)
	if ok {
		a.work(func() error { return a.r.SaveConfig(context.Background(), path, text, false) })
	}
}
func (a *app) extensions() {
	a.withSite(func(s *settings.Site) {
		text := "enable=" + strings.Join(s.ExtensionsOn, ",") + "\r\ndisable=" + strings.Join(s.ExtensionsOff, ",")
		value, ok, err := a.textDialog(a.t("extensions")+" · "+s.Domain, text, false)
		a.fail(err)
		if !ok {
			return
		}
		var on, off []string
		for _, line := range strings.Split(value, "\n") {
			pair := strings.SplitN(strings.TrimSpace(line), "=", 2)
			if len(pair) != 2 {
				continue
			}
			names := []string{}
			for _, v := range strings.Split(pair[1], ",") {
				if v = strings.TrimSpace(v); v != "" {
					names = append(names, v)
				}
			}
			if pair[0] == "enable" {
				on = names
			}
			if pair[0] == "disable" {
				off = names
			}
		}
		a.siteWork(func(site *settings.Site) error { return a.r.SetSiteExtensions(context.Background(), site, on, off) })
	})
}
