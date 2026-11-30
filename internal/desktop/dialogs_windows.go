//go:build windows

package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
)

// dialogMargins and dialogButton keep every dialog on the same grid.
var dialogMargins = d.Margins{Left: 20, Top: 18, Right: 20, Bottom: 18}

func (a *app) dialogButton(target **walk.PushButton, text string, click func()) d.PushButton {
	return d.PushButton{AssignTo: target, Text: text, MinSize: d.Size{Width: a.u(104), Height: a.u(buttonHeight)}, OnClicked: click}
}

// create offers exactly two ways to add a project: an empty one, or a folder
// that already holds a site. Applications are installed from the project
// afterwards (installApplication), not chosen here.
func (a *app) create() {
	var dlg *walk.Dialog
	var name, title, dir *walk.LineEdit
	var php, db *walk.ComboBox
	var blank, existing *walk.RadioButton
	var transfer *walk.CheckBox
	var credentials *walk.Composite
	var username, password *walk.LineEdit
	var home transferHomeEditor
	var hint, dirLabel *walk.Label
	var ok, cancel *walk.PushButton
	var o engine.CreateOptions
	importing := false
	var transferAccount engine.TransferAccount
	phpValues, phpLabels := a.sitePHPChoices()
	databaseValues := []string{"mysql80", "mysql57", "sqlite", "none"}
	databaseIndex := 0
	if a.s.MySQLActive == "mysql57" {
		databaseIndex = 1
	}
	update := func() {
		blank.SetChecked(!importing)
		existing.SetChecked(importing)
		if importing {
			_ = hint.SetText(a.tr("接入一个已有网站的目录，目录中的文件保持不变。", "A folder that already holds a site. Its files stay as they are.", "既存サイトのフォルダーを登録します。ファイルは変更しません。"))
			_ = dirLabel.SetText(a.tr("已有目录", "Existing folder", "既存フォルダー"))
			_ = ok.SetText(a.tr("导入", "Import", "追加"))
		} else {
			_ = hint.SetText(a.tr("创建空项目，之后可在项目中安装 YikaiCMS 或 WordPress。", "An empty project. YikaiCMS or WordPress can be installed in it later.", "空のプロジェクトを作成します。YikaiCMS / WordPress は後からインストールできます。"))
			_ = dirLabel.SetText(a.tr("目录（可留空）", "Folder (optional)", "フォルダー（任意）"))
			_ = ok.SetText(a.tr("创建", "Create", "作成"))
		}
	}
	choose := func(value bool) func() { return func() { importing = value; update() } }
	projectDomain := func() string {
		domain := strings.ToLower(strings.TrimSpace(name.Text()))
		if domain != "" && !strings.Contains(domain, ".") {
			domain += ".localhost"
		}
		if settings.ValidDomain(domain) {
			return domain
		}
		return ""
	}
	home.independent = func() string {
		if domain := projectDomain(); domain != "" {
			return a.r.TransferProjectDirectory(&settings.Site{Domain: domain})
		}
		return ""
	}
	home.project = func() string {
		if path := dir.Text(); path != "" {
			absolute, _ := filepath.Abs(path)
			return absolute
		}
		if domain := projectDomain(); domain != "" {
			return a.r.Path("wwwroot", domain)
		}
		return ""
	}
	updateTransfer := func() {
		credentials.SetVisible(transfer.Checked())
		home.refresh()
		if !transfer.Checked() || username.Text() != "" {
			return
		}
		user, err := engine.GenerateTransferUsername(name.Text())
		if err != nil {
			a.fail(err)
			return
		}
		secret, err := engine.GenerateTransferPassword()
		if err != nil {
			a.fail(err)
			return
		}
		_ = username.SetText(user)
		_ = password.SetText(secret)
	}
	updateDatabase := func() {
		if db != nil {
			enabled := choiceValue(php, phpValues) != settings.PHPDisabled
			if !enabled {
				_ = db.SetCurrentIndex(len(databaseValues) - 1)
			}
			db.SetEnabled(enabled)
		}
	}
	accept := func() {
		if strings.TrimSpace(name.Text()) == "" {
			walk.MsgBox(dlg, a.t("error"), a.tr("请输入项目名称。", "Enter a project name.", "プロジェクト名を入力してください。"), walk.MsgBoxOK)
			return
		}
		if importing && strings.TrimSpace(dir.Text()) == "" {
			walk.MsgBox(dlg, a.t("error"), a.tr("请选择已有项目目录。", "Choose an existing project folder.", "既存のプロジェクトフォルダーを選択してください。"), walk.MsgBoxOK)
			return
		}
		template := "php"
		if importing {
			template = "import"
		}
		if transfer.Checked() {
			if strings.TrimSpace(username.Text()) == "" || password.Text() == "" || engine.ValidateTransferPassword(password.Text()) != nil {
				walk.MsgBox(dlg, a.t("error"), a.tr("请填写用户名和至少 8 位、含大小写字母的密码。", "Enter a username and a password of at least 8 characters with uppercase and lowercase letters.", "ユーザー名と、大文字・小文字を含む 8 文字以上のパスワードを入力してください。"), walk.MsgBoxOK)
				return
			}
			homePath, valid := a.validateTransferHome(dlg, &home)
			if !valid {
				return
			}
			transferAccount = engine.TransferAccount{Username: strings.TrimSpace(username.Text()), Password: password.Text(), Home: homePath, Status: 1}
		}
		o = engine.CreateOptions{Name: name.Text(), Title: title.Text(), Directory: dir.Text(), Template: template, PHP: choiceValue(php, phpValues), Database: choiceValue(db, databaseValues)}
		dlg.Accept()
	}
	browse := func() {
		fd := walk.FileDialog{Title: a.t("folder"), InitialDirPath: a.s.Root}
		if yes, e := fd.ShowBrowseFolder(dlg); e == nil && yes {
			_ = dir.SetText(fd.FilePath)
		}
	}
	result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.t("new"), MinSize: d.Size{Width: 580, Height: 380}, Layout: d.VBox{Margins: dialogMargins, Spacing: 12}, DefaultButton: &ok, CancelButton: &cancel, Children: []d.Widget{
		d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: 24}, Children: []d.Widget{
			d.RadioButton{AssignTo: &blank, Alignment: d.AlignHNearVCenter, Text: a.tr("空白项目", "Blank project", "空のプロジェクト"), OnClicked: choose(false)},
			d.RadioButton{AssignTo: &existing, Alignment: d.AlignHNearVCenter, Text: a.tr("导入项目", "Import project", "プロジェクトをインポート"), OnClicked: choose(true)},
			d.HSpacer{},
		}},
		d.Label{AssignTo: &hint, Text: " ", EllipsisMode: d.EllipsisEnd},
		d.Composite{Layout: d.Grid{Columns: 2, MarginsZero: true, Spacing: 10}, Children: []d.Widget{
			d.Label{Text: a.tr("项目名称 / 域名", "Name / domain", "名前 / ドメイン")}, d.LineEdit{AssignTo: &name, CueBanner: "demo → demo.localhost", OnTextChanged: home.refresh},
			d.Label{Text: a.tr("显示名称", "Title", "表示名")}, d.LineEdit{AssignTo: &title},
			d.Label{AssignTo: &dirLabel, Text: " "}, d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{d.LineEdit{AssignTo: &dir, OnTextChanged: home.refresh}, d.PushButton{Text: "…", MinSize: d.Size{Width: 40}, MaxSize: d.Size{Width: 40}, OnClicked: browse}}},
			d.Label{Text: "PHP"}, d.ComboBox{AssignTo: &php, Model: phpLabels, CurrentIndex: a.phpIndex(a.s.PHPDefault), OnCurrentIndexChanged: updateDatabase},
			d.Label{Text: a.tr("数据库", "Database", "データベース")}, d.ComboBox{AssignTo: &db, Model: []string{"MySQL 8.0", "MySQL 5.7", "SQLite", a.tr("无数据库", "No database", "データベースなし")}, CurrentIndex: databaseIndex},
		}},
		d.CheckBox{AssignTo: &transfer, Alignment: d.AlignHNearVCenter, Text: a.tr("同时配置文件传输账号", "Also set up a file transfer account", "ファイル転送アカウントも設定する"), OnCheckedChanged: updateTransfer},
		d.Composite{AssignTo: &credentials, Visible: false, Layout: d.Grid{Columns: 2, MarginsZero: true, Spacing: 10}, Children: []d.Widget{
			d.Label{Text: a.tr("用户名", "Username", "ユーザー名")}, d.LineEdit{AssignTo: &username},
			d.Label{Text: a.tr("密码", "Password", "パスワード")}, d.LineEdit{AssignTo: &password},
			d.Label{Text: a.tr("上传目录", "Upload folder", "アップロード先")}, a.transferHomeField(&dlg, &home, transferHomeIndependent),
		}},
		d.VSpacer{},
		d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{d.HSpacer{}, a.dialogButton(&ok, " ", accept), a.dialogButton(&cancel, a.t("cancel"), func() { dlg.Cancel() })}},
	}}, update)
	a.fail(err)
	if result != walk.DlgCmdOK {
		return
	}

	a.work(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if transferAccount.Username != "" {
			if !a.r.Alive(engine.TransferService) {
				options, err := a.r.TransferOptions()
				if err != nil {
					return err
				}
				if err := a.r.StartTransfer(ctx, options); err != nil {
					return err
				}
			}
			if err := a.r.CheckNewTransferUsername(ctx, transferAccount.Username); err != nil {
				return err
			}
		}
		site, err := a.r.Create(ctx, o)
		if err != nil || transferAccount.Username == "" {
			return err
		}
		if err := a.r.SaveTransferAccount(ctx, site.ID, transferAccount, true, false); err != nil {
			return fmt.Errorf("%s: %w", a.tr("项目已创建，但账号未保存", "Project created, but the transfer account was not saved", "プロジェクトは作成済みですが、転送アカウントを保存できませんでした"), err)
		}
		return nil
	})
}
func (a *app) phpChoices() []string {
	versions := a.r.InstalledPHPVersions()
	if len(versions) == 0 {
		return settings.BundledPHPVersions
	}
	return versions
}
func (a *app) phpIndex(v string) int {
	for i, version := range a.phpChoices() {
		if v == version {
			return i
		}
	}
	return 0
}
func (a *app) sitePHPChoices() ([]string, []string) {
	versions := a.phpChoices()
	return append(slices.Clone(versions), settings.PHPDisabled),
		append(slices.Clone(versions), a.tr("禁用（纯 HTML）", "Disabled (static HTML)", "無効（HTML のみ）"))
}
func (a *app) edit() {
	a.withSite(func(s *settings.Site) {
		var dlg *walk.Dialog
		var title, admin *walk.LineEdit
		var php *walk.ComboBox
		var port *walk.NumberEdit
		var ok, cancel *walk.PushButton
		var newTitle, newPHP, newAdmin string
		var newPort int
		values, labels := a.sitePHPChoices()
		capture := func() {
			newTitle, newPHP, newAdmin, newPort = title.Text(), choiceValue(php, values), strings.Trim(admin.Text(), "/"), int(port.Value())
		}
		result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.t("edit") + " · " + s.Domain, MinSize: d.Size{Width: 520, Height: 340}, Layout: d.VBox{}, DefaultButton: &ok, CancelButton: &cancel, Children: []d.Widget{
			d.Label{Text: s.Domain}, d.Label{Text: a.tr("显示名称", "Title", "表示名")}, d.LineEdit{AssignTo: &title, Text: s.Title}, d.Label{Text: "PHP"}, d.ComboBox{AssignTo: &php, Model: labels, CurrentIndex: max(0, slices.Index(values, s.PHP))}, d.Label{Text: a.tr("HTTP 端口（保存后固定）", "HTTP port (saved as pinned)", "HTTP ポート（保存すると固定）")}, d.NumberEdit{AssignTo: &port, MinValue: 1, MaxValue: 65535, Value: float64(s.HTTPPort), Decimals: 0}, d.Label{Text: a.tr("后台入口路径", "Admin path", "管理画面パス")}, d.LineEdit{AssignTo: &admin, Text: s.AdminPath}, d.Composite{Layout: d.HBox{}, Children: []d.Widget{d.HSpacer{}, d.PushButton{AssignTo: &ok, Text: a.t("save"), OnClicked: func() { capture(); dlg.Accept() }}, d.PushButton{AssignTo: &cancel, Text: a.t("cancel"), OnClicked: func() { dlg.Cancel() }}}},
		}})
		a.fail(err)
		if result != walk.DlgCmdOK {
			return
		}

		a.siteWork(func(site *settings.Site) error {
			return a.r.EditSite(context.Background(), site, newTitle, newPHP, newAdmin, newPort)
		})
	})
}
func (a *app) preferences() {
	var dlg *walk.Dialog
	var web, php, mysql, theme, ipSite *walk.ComboBox
	var tray, lan, enablePHP, enableMySQL *walk.CheckBox
	var font, sharedPort *walk.NumberEdit
	var ok, cancel *walk.PushButton
	var server, version, engineKind, newTheme, ipSiteID string
	var fontSize float64
	var toTray, lanOn, startPHP, startMySQL bool
	var httpPort int
	ipSiteIDs := []string{""}
	ipSiteLabels := []string{a.tr("未设置", "None", "未設定")}
	ipSiteIndex := 0
	for _, site := range a.s.Sites {
		ipSiteIDs = append(ipSiteIDs, site.ID)
		ipSiteLabels = append(ipSiteLabels, site.Domain)
		if site.ID == a.s.DefaultIPSiteID {
			ipSiteIndex = len(ipSiteIDs) - 1
		}
	}
	capture := func() {
		server, version, engineKind, newTheme, fontSize, toTray, lanOn = choiceValue(web, []string{"nginx", "apache"}), php.Text(), choiceValue(mysql, []string{"mysql80", "mysql57"}), choiceValue(theme, []string{"light", "dark", "system"}), font.Value(), tray.Checked(), lan.Checked()
		ipSiteID = choiceValue(ipSite, ipSiteIDs)
		httpPort = int(sharedPort.Value())
		startPHP, startMySQL = enablePHP.Checked(), enableMySQL.Checked()
		if ipSiteID != "" && httpPort == 0 {
			walk.MsgBox(dlg, a.t("error"), a.tr("请为 IP 默认站点设置共享 HTTP 端口，例如 80 或 8080。", "Set a shared HTTP port for the IP default site, such as 80 or 8080.", "IP の既定サイトには、80 や 8080 などの共有 HTTP ポートを設定してください。"), walk.MsgBoxOK)
			return
		}
		dlg.Accept()
	}
	wi, mi, ti := 0, 0, 0
	if a.s.WebServer == "apache" {
		wi = 1
	}
	if a.s.MySQLActive == "mysql57" {
		mi = 1
	}
	if a.s.Theme == "dark" {
		ti = 1
	}
	if a.s.Theme == "system" {
		ti = 2
	}
	result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.t("config"), MinSize: d.Size{Width: 555, Height: 500}, Layout: d.VBox{Margins: d.Margins{Left: 20, Top: 20, Right: 20, Bottom: 20}, Spacing: 12, Alignment: d.AlignHNearVNear}, DefaultButton: &ok, CancelButton: &cancel, Children: []d.Widget{
		d.Composite{Layout: d.Grid{Columns: 2, MarginsZero: true, Spacing: 12, Alignment: d.AlignHNearVNear}, Children: []d.Widget{
			d.Label{Text: a.tr("Web 服务器", "Web server", "Web サーバー")}, d.ComboBox{AssignTo: &web, Model: []string{"Nginx", "Apache"}, CurrentIndex: wi}, d.Label{Text: a.tr("默认 PHP", "Default PHP", "既定 PHP")}, d.ComboBox{AssignTo: &php, Model: a.phpChoices(), CurrentIndex: a.phpIndex(a.s.PHPDefault)}, d.Label{Text: a.tr("默认数据库", "Default database", "既定データベース")}, d.ComboBox{AssignTo: &mysql, Model: []string{"MySQL 8.0", "MySQL 5.7"}, CurrentIndex: mi}, d.Label{Text: a.tr("主题", "Theme", "テーマ")}, d.ComboBox{AssignTo: &theme, Model: []string{a.tr("浅色", "Light", "ライト"), a.tr("深色", "Dark", "ダーク"), a.tr("跟随系统", "Use system setting", "システムに合わせる")}, CurrentIndex: ti}, d.Label{Text: a.tr("字号", "Font size", "文字サイズ")}, d.NumberEdit{AssignTo: &font, MinValue: 9, MaxValue: 13, Value: a.s.FontSize, Decimals: 0},
			d.Label{Text: a.tr("IP 默认站点", "IP default site", "IP の既定サイト")}, d.ComboBox{AssignTo: &ipSite, Model: ipSiteLabels, CurrentIndex: ipSiteIndex},
			d.Label{Text: a.tr("共享 HTTP 端口（0 为关闭）", "Shared HTTP port (0 to disable)", "共有 HTTP ポート（0 で無効）")}, d.NumberEdit{AssignTo: &sharedPort, Value: float64(a.s.SharedHTTPPort), MinValue: 0, MaxValue: 65535, Decimals: 0},
		}}, d.Composite{Layout: d.VBox{MarginsZero: true, Spacing: 10, Alignment: d.AlignHNearVNear}, Children: []d.Widget{
			d.CheckBox{AssignTo: &enablePHP, Alignment: d.AlignHNearVNear, Text: a.tr("启动项目环境时同时启动 PHP", "Start PHP with the project environment", "プロジェクト環境と同時に PHP を起動"), Checked: !a.s.SkipPHPOnEnvironmentStart},
			d.CheckBox{AssignTo: &enableMySQL, Alignment: d.AlignHNearVNear, Text: a.tr("启动项目环境时同时启动所需 MySQL", "Start required MySQL services with the project environment", "プロジェクト環境と同時に必要な MySQL を起動"), Checked: !a.s.SkipMySQLOnEnvironmentStart},
			d.CheckBox{AssignTo: &tray, Alignment: d.AlignHNearVNear, Text: a.tr("关闭到系统托盘", "Close to system tray", "閉じるとトレイに格納"), Checked: a.s.MinimizeToTray}, d.CheckBox{AssignTo: &lan, Alignment: d.AlignHNearVNear, Text: a.tr("允许局域网访问（仅网站）", "Allow LAN access (websites only)", "LAN アクセスを許可（サイトのみ）"), Checked: a.s.LANAccess},
		}}, d.Label{Text: a.tr("IP 入口使用 HTTP。开启局域网访问后，其他设备也能访问。", "The IP entry uses HTTP. Enable LAN access to connect from another device.", "IP 入口は HTTP を使用します。他の端末からは LAN アクセスを有効にしてください。")}, d.Label{Text: a.tr("主题和字号在重新打开面板后生效。", "Reopen the panel to apply theme and font changes.", "テーマと文字サイズは再起動後に反映されます。")}, d.VSpacer{},
		d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: 8}, Children: []d.Widget{d.HSpacer{}, d.PushButton{AssignTo: &ok, Text: a.t("save"), MinSize: d.Size{Width: 96, Height: 34}, OnClicked: capture}, d.PushButton{AssignTo: &cancel, Text: a.t("cancel"), MinSize: d.Size{Width: 96, Height: 34}, OnClicked: func() { dlg.Cancel() }}}},
	}})
	a.fail(err)
	if result != walk.DlgCmdOK {
		return
	}

	a.work(func() error {
		old := *a.s
		a.s.WebServer = server
		a.s.PHPDefault = version
		a.s.MySQLActive = engineKind
		a.s.Theme = newTheme
		a.s.FontSize = fontSize
		a.s.MinimizeToTray = toTray
		a.s.LANAccess = lanOn
		a.s.SkipPHPOnEnvironmentStart = !startPHP
		a.s.SkipMySQLOnEnvironmentStart = !startMySQL
		a.s.DefaultIPSiteID = ipSiteID
		a.s.SharedHTTPPort = httpPort
		if httpPort != 0 && (httpPort != old.SharedHTTPPort || ipSiteID != old.DefaultIPSiteID) && a.r.SharedPort() == 0 {
			*a.s = old
			return fmt.Errorf(a.tr("共享 HTTP 端口 %d 已被占用，请换一个端口。", "Shared HTTP port %d is in use. Choose a different port.", "共有 HTTP ポート %d は使用中です。別のポートを選択してください。"), httpPort)
		}
		if err := a.s.Save(); err != nil {
			*a.s = old
			return err
		}
		if (server != old.WebServer || lanOn != old.LANAccess || ipSiteID != old.DefaultIPSiteID || httpPort != old.SharedHTTPPort) && a.r.Alive(old.WebServer) {
			if err := a.r.Reload(context.Background()); err != nil {
				*a.s = old
				_ = a.s.Save()
				_ = a.r.Reload(context.Background())
				return err
			}
		}
		return nil
	})
}

// Display labels may be translated; persist stable configuration keys by index.
func choiceValue(combo *walk.ComboBox, values []string) string {
	i := combo.CurrentIndex()
	if i < 0 || i >= len(values) {
		return ""
	}
	return values[i]
}
func (a *app) chooseConfig() string {
	keys := []string{"nginx", "apache", "mysql80", "mysql57"}
	for _, v := range a.phpChoices() {
		keys = append(keys, "php"+v)
	}
	var dlg *walk.Dialog
	var choice *walk.ComboBox
	var ok, cancel *walk.PushButton
	var configKey string
	capture := func() { configKey = choice.Text() }
	result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.t("files"), MinSize: d.Size{Width: 430, Height: 160}, Layout: d.VBox{}, DefaultButton: &ok, CancelButton: &cancel, Children: []d.Widget{d.ComboBox{AssignTo: &choice, Model: keys, CurrentIndex: 0}, d.Composite{Layout: d.HBox{}, Children: []d.Widget{d.HSpacer{}, d.PushButton{AssignTo: &ok, Text: a.t("save"), OnClicked: func() { capture(); dlg.Accept() }}, d.PushButton{AssignTo: &cancel, Text: a.t("cancel"), OnClicked: func() { dlg.Cancel() }}}}}})
	a.fail(err)
	if result != walk.DlgCmdOK {
		return ""
	}
	path, e := a.r.ConfigPath(configKey)
	a.fail(e)
	return path
}
