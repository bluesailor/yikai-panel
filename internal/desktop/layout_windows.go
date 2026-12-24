//go:build windows

package desktop

import (
	"context"
	"fmt"
	"strings"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/bluesailor/yikai-panel/internal/version"
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
)

// Sizes are in 96-dpi units; Walk scales them to the monitor.
const (
	edge         = 16  // window edge to content
	gap          = 8   // between related controls
	sidebarWidth = 300 // project list column
	actionWidth  = 168 // widest caption in the three languages plus padding
	buttonHeight = 32
)

func (a *app) showAbout() {
	const website = "https://panel.yikai.cn/"
	var dlg *walk.Dialog
	var closeButton *walk.PushButton
	_, err := a.runDialog(d.Dialog{
		AssignTo: &dlg, Title: a.t("about"), MinSize: d.Size{Width: a.u(400)},
		Layout: d.VBox{Margins: dialogMargins, Spacing: gap}, CancelButton: &closeButton,
		Children: []d.Widget{
			d.Label{Text: version.Product + " " + version.Number, Font: d.Font{Bold: true, PointSize: int(a.s.FontSize) + 3}},
			d.Label{Text: "Native Windows / Go · Apache License 2.0"},
			d.LinkLabel{
				Text:            a.tr("官方网站", "Website", "公式サイト") + "  <a>" + website + "</a>",
				OnLinkActivated: func(*walk.LinkLabelLink) { a.fail(platform.Open(website)) },
			},
			d.Label{Text: a.tr("安装目录", "Installation folder", "インストール先")},
			d.LineEdit{Text: a.s.Root, ReadOnly: true},
			d.Composite{Layout: d.HBox{MarginsZero: true}, Children: []d.Widget{
				d.HSpacer{},
				a.dialogButton(&closeButton, a.tr("关闭", "Close", "閉じる"), func() { dlg.Cancel() }),
			}},
		},
	})
	a.fail(err)
}

// u scales a size chosen for the default 10-point font to the font size set
// in Settings, so captions fit their buttons at every size.
func (a *app) u(size int) int { return int(float64(size)*a.s.FontSize/10 + 0.5) }

// fixed returns a button that keeps its width when the window grows, so a
// maximized window does not stretch captions across the screen.
func (a *app) fixed(key string, width int, click func()) d.PushButton {
	size := d.Size{Width: a.u(width), Height: a.u(buttonHeight)}
	return d.PushButton{Text: a.t(key), MinSize: size, MaxSize: size, OnClicked: click}
}

func (a *app) shell(language **walk.ComboBox) d.MainWindow {
	r, s := a.r, a.s
	action := func(key string, click func()) d.PushButton { return a.fixed(key, actionWidth, click) }
	link := func(key, url string) d.Action {
		return d.Action{Text: a.t(key), OnTriggered: func() { a.fail(platform.Open(url)) }}
	}
	toolbarButton := func(key string, width int, click func()) d.PushButton {
		button := a.fixed(key, width, click)
		button.Image = commandIcon(key)
		return button
	}
	serviceBadges := make([]d.Widget, 0, len(a.serviceStatus)+1)
	for i, service := range footerServices {
		serviceBadges = append(serviceBadges, a.serviceStatus[i].widget(a.serviceActions(service)...))
	}
	serviceBadges = append(serviceBadges, d.HSpacer{})
	return d.MainWindow{AssignTo: &a.window, Title: a.t("title"), MinSize: d.Size{Width: a.u(920), Height: a.u(660)}, Size: d.Size{Width: a.u(1180), Height: a.u(800)}, Font: d.Font{Family: "Microsoft YaHei UI", PointSize: int(s.FontSize)}, Layout: d.VBox{MarginsZero: true, SpacingZero: true},
		MenuItems: []d.MenuItem{
			d.Menu{Text: a.t("tools"), Items: []d.MenuItem{
				d.Action{Text: a.t("ports"), OnTriggered: func() { a.showText(a.t("ports"), r.PortReport()) }},
				d.Action{Text: a.t("scan"), OnTriggered: a.scan},
				d.Action{Text: a.tr("恢复为新项目", "Restore as new project", "新規プロジェクトとして復元"), OnTriggered: a.restoreProject},
				d.Action{Text: a.t("hosts"), OnTriggered: func() { a.work(func() error { return r.SyncHosts() }) }},
				d.Action{Text: a.t("logs"), OnTriggered: func() { a.fail(platform.Open(r.Path("logs"))) }},
				d.Separator{},
				d.Menu{Text: a.t("pgDownload"), Items: []d.MenuItem{
					link("pgInstaller", "https://www.enterprisedb.com/downloads/postgres-postgresql-downloads"),
					link("pgArchive", "https://www.enterprisedb.com/download-postgresql-binaries"),
					link("pgGuide", "https://www.enterprisedb.com/docs/supported-open-source/postgresql/installing/windows/"),
				}},
			}},
			d.Menu{Text: a.t("config"), Items: []d.MenuItem{
				d.Action{Text: a.t("config"), OnTriggered: a.preferences},
				d.Action{Text: a.t("databaseSettings"), OnTriggered: a.databaseSettings},
				d.Action{Text: a.t("files"), OnTriggered: a.configFile},
				d.Action{Text: a.t("extensions"), OnTriggered: a.extensions},
				d.Action{Text: a.t("sslTrust"), OnTriggered: func() {
					if walk.MsgBox(a.window, a.t("sslTrust"), "Yikai Panel Local Root → Current User / Trusted Root Certification Authorities", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) == walk.DlgCmdYes {
						a.work(func() error { return r.TrustCA(context.Background()) })
					}
				}}}},
			d.Menu{Text: a.t("services"), Items: a.serviceMenu()},
			d.Action{Text: a.t("about"), OnTriggered: a.showAbout},
			d.Action{Text: a.t("exit"), OnTriggered: func() { a.exit = true; a.window.Close() }},
		},
		Children: []d.Widget{
			d.Composite{AssignTo: &a.toolbar, Layout: d.HBox{Margins: d.Margins{Left: edge, Top: 10, Right: edge, Bottom: 0}, Spacing: gap}, Children: []d.Widget{
				toolbarButton("start", 166, func() { a.work(func() error { return r.StartEnvironment(context.Background()) }) }),
				toolbarButton("stop", 166, func() { a.work(func() error { return r.Stop(context.Background()) }) }),
				toolbarButton("refresh", 128, func() { a.work(func() error { return nil }) }),
				d.HSpacer{},
				d.ComboBox{AssignTo: language, Model: []string{"简体中文", "English", "日本語"}, MinSize: d.Size{Width: 130}, MaxSize: d.Size{Width: 130}, CurrentIndex: languageIndex(s.Language), OnCurrentIndexChanged: func() { a.chooseLanguage(*language) }},
			}},
			d.Composite{StretchFactor: 1, Layout: d.HBox{Margins: d.Margins{Left: edge, Top: 10, Right: edge, Bottom: 10}, Spacing: 12}, Children: []d.Widget{
				d.Composite{AssignTo: &a.sidebar, Name: "project-sidebar", MinSize: d.Size{Width: sidebarWidth}, MaxSize: d.Size{Width: sidebarWidth}, Layout: d.VBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{
					d.LineEdit{AssignTo: &a.search, CueBanner: a.t("search"), OnTextChanged: func() { a.refreshList("") }},
					d.CheckBox{AssignTo: &a.stars, Alignment: d.AlignHNearVCenter, Text: a.t("stars"), OnCheckedChanged: func() { a.refreshList("") }},
					d.TableView{AssignTo: &a.list, Name: "project-list", StretchFactor: 1, Model: &a.projectRows,
						NotSortableByHeaderClick: true, AlternatingRowBG: !a.dark(), LastColumnStretched: true,
						Columns: []d.TableViewColumn{
							{Title: a.tr("项目", "Project", "プロジェクト"), Width: 88},
							{Title: a.tr("域名", "Domain", "ドメイン"), Width: 148},
							{Title: a.tr("状态", "Status", "状態"), Width: 64},
						},
						OnCurrentIndexChanged: a.selectSite},
					d.PushButton{Text: a.t("new"), Image: commandIcon("new"), MinSize: d.Size{Height: a.u(38)},
						Font: d.Font{Family: "Microsoft YaHei UI", PointSize: int(s.FontSize), Bold: true}, OnClicked: a.create},
				}},
				d.Composite{StretchFactor: 1, Layout: d.VBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{
					d.Label{AssignTo: &a.heading, Text: a.t("empty"), EllipsisMode: d.EllipsisEnd, Font: d.Font{Family: "Microsoft YaHei UI", PointSize: int(s.FontSize) + 5, Bold: true}},
					d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: 12}, Children: []d.Widget{
						d.Label{AssignTo: &a.url, Text: " ", EllipsisMode: d.EllipsisEnd, Alignment: d.AlignHNearVCenter},
						a.projectStatus.widget(),
						d.HSpacer{},
					}},
					d.TextEdit{Name: "project-summary", AssignTo: &a.detail, Text: " ", ReadOnly: true, MinSize: d.Size{Height: a.u(126)}, MaxSize: d.Size{Height: a.u(126)}},
					d.ScrollView{AssignTo: &a.actions, VerticalFixed: true, Layout: d.Grid{Columns: 3, MarginsZero: true, Spacing: gap}, MinSize: d.Size{Height: a.actionRows(3)}, MaxSize: d.Size{Height: a.actionRows(3)}, OnSizeChanged: a.placeActions, Children: []d.Widget{
						action("open", func() { a.withSite(func(s *settings.Site) { a.fail(platform.Open(r.SiteURL(s))) }) }),
						action("admin", a.openAdmin),
						action("database", a.openDatabase),
						action("folder", func() { a.withSite(func(s *settings.Site) { a.fail(platform.Open(s.Directory)) }) }),
						action("backupProject", a.backupProject),
						action("startSite", func() { a.siteWork(func(s *settings.Site) error { return r.StartSite(context.Background(), s) }) }),
						action("stopSite", func() { a.siteWork(func(s *settings.Site) error { return r.StopSite(context.Background(), s) }) }),
						action("edit", a.edit),
						action("rewrite", a.rewrite),
						action("https", a.https),
						action("installApp", a.installApplication),
						action("update", a.checkUpdate),
						action("resetAdmin", a.resetAdmin),
						action("star", func() { a.siteWork(func(s *settings.Site) error { s.Starred = !s.Starred; return a.s.Save() }) }),
						action("remove", a.remove),
					}},
					d.TextEdit{AssignTo: &a.log, ReadOnly: true, VScroll: true, MinSize: d.Size{Height: 90}, StretchFactor: 1},
				}},
			}},
			d.Composite{Name: "hairline", MinSize: d.Size{Height: 1}, MaxSize: d.Size{Height: 1}, Layout: d.HBox{MarginsZero: true}},
			d.Composite{Name: "service-status", Layout: d.VBox{SpacingZero: true, Margins: d.Margins{Left: edge, Top: 9, Right: edge, Bottom: 10}}, Children: []d.Widget{
				d.Composite{AssignTo: &a.serviceStrip, Layout: d.HBox{MarginsZero: true, Spacing: 10}, Children: serviceBadges},
				d.Label{AssignTo: &a.status, Text: a.t("ready"), EllipsisMode: d.EllipsisEnd, Visible: false},
			}},
		},
	}
}

func (a *app) chooseLanguage(combo *walk.ComboBox) {
	if a.busy || combo == nil {
		return
	}
	lang := []string{"zh", "en", "ja"}[combo.CurrentIndex()]
	if lang == a.s.Language {
		return
	}
	a.work(func() error {
		old := a.s.Language
		a.s.Language = lang
		if err := a.s.Save(); err != nil {
			a.s.Language = old
			a.window.Synchronize(func() { _ = combo.SetCurrentIndex(languageIndex(old)) })
			return err
		}
		return nil
	}, a.applyLanguage)
}

func (a *app) openAdmin() {
	a.withSite(func(s *settings.Site) {
		path := strings.Trim(s.AdminPath, "/")
		if path == "" {
			path = "admin"
			if s.Template == "wordpress" {
				path = "wp-admin"
			}
		}
		a.fail(platform.Open(a.r.SiteURL(s) + path + "/"))
	})
}

func (a *app) openDatabase() {
	a.withSite(func(s *settings.Site) {
		if a.r.HeidiSQLAvailable() {
			a.siteWork(func(site *settings.Site) error { return a.r.OpenHeidiSQL(context.Background(), site) })
			return
		}
		a.fail(platform.Open(fmt.Sprintf("http://127.0.0.1:%d/?site=%s&lang=%s", a.s.DBManagerPort, s.ID, a.s.Language)))
	})
}

func (a *app) checkUpdate() {
	a.siteWork(func(s *settings.Site) error {
		result, e := a.r.CheckSiteUpdate(context.Background(), s)
		if e == nil {
			a.r.Log(result)
		}
		return e
	})
}

func (a *app) databaseLabel(kind string) string {
	switch kind {
	case "mysql80":
		return "MySQL 8.0"
	case "mysql57":
		return "MySQL 5.7"
	case "sqlite":
		return "SQLite"
	}
	return a.tr("无数据库", "No database", "データベースなし")
}

func (a *app) serviceLabel(key string) string {
	switch key {
	case "web", "php", "dbpage":
		return a.t(key)
	case "nginx":
		return "Nginx"
	case "apache":
		return "Apache"
	case "mysql80":
		return "MySQL 8.0"
	case "mysql57":
		return "MySQL 5.7"
	case "php-db":
		return a.tr("数据库页面", "Database page", "データベースページ")
	}
	if php, ok := strings.CutPrefix(key, "php"); ok && settings.ValidPHP(php) {
		return "PHP " + php
	}
	return key
}

// summary is the text of the project box: one fact per line, labelled in the
// current language, without blank lines between them.
func (a *app) summary(s *settings.Site) string {
	application := a.tr("未安装（可通过“安装程序”安装）", "Not installed (see Install application)", "未インストール（「アプリをインストール」から導入）")
	if product, number := engine.DetectVersion(s.Directory); product != "" {
		application = product + " " + number
	}
	database := a.databaseLabel(s.Database)
	if s.DatabaseName != "" && s.Database != "none" {
		database += " · " + s.DatabaseName
	}
	runtime := "PHP " + s.PHP
	if !s.UsesPHP() {
		runtime = a.tr("纯 HTML", "Static HTML", "HTML のみ")
	}
	rows := [][2]string{
		{a.tr("程序", "Application", "アプリ"), application},
		{a.tr("环境", "Runtime", "環境"), fmt.Sprintf("%s · HTTP %d", runtime, s.HTTPPort)},
		{a.tr("数据库", "Database", "データベース"), database},
		{a.tr("目录", "Folder", "フォルダー"), s.Directory},
	}
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = row[0] + a.tr("：", ": ", "：") + row[1]
	}
	return strings.Join(lines, "\r\n")
}

const actionCount = 15

// actionRows is the height of the button block at a column count.
func (a *app) actionRows(columns int) int {
	rows := (actionCount + columns - 1) / columns
	return rows*a.u(buttonHeight) + (rows-1)*gap
}

// placeActions arranges the project buttons in as many columns as fit the
// width. The buttons keep their size, so a wider window gets fewer rows
// instead of wider buttons. The block is a scroll view only so that its
// content does not dictate a minimum window width; it never needs to scroll.
func (a *app) placeActions() {
	if a.actions == nil {
		return
	}
	grid, ok := a.actions.Layout().(*walk.GridLayout)
	count := a.actions.Children().Len()
	available := walk.IntTo96DPI(a.actions.WidthPixels(), a.actions.DPI())
	columns := max(3, min(count, (available+gap)/(a.u(actionWidth)+gap)))
	if !ok || columns == a.actionColumns {
		return
	}
	a.actionColumns = columns
	// Moving a button clears the cell it leaves, which another button may
	// already have taken; the second pass claims every cell again.
	for pass := 0; pass < 2; pass++ {
		for i := 0; i < count; i++ {
			_ = grid.SetRange(a.actions.Children().At(i), walk.Rectangle{X: i % columns, Y: i / columns, Width: 1, Height: 1})
		}
	}
	size := walk.Size{Height: a.actionRows(columns)}
	_ = a.actions.SetMinMaxSize(size, size)
	a.actions.RequestLayout()
}
