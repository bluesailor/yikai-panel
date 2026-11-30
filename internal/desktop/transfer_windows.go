//go:build windows

package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
)

func (a *app) transferTitle() string {
	return a.tr("文件传输（SFTP / FTPS / FTP）", "File transfer (SFTP / FTPS / FTP)", "ファイル転送（SFTP / FTPS / FTP）")
}

const (
	transferHomeIndependent = iota
	transferHomeProject
	transferHomeCustom
)

type transferHomeEditor struct {
	mode        *walk.ComboBox
	path        *walk.LineEdit
	browse      *walk.PushButton
	independent func() string
	project     func() string
	custom      string
}

func (e *transferHomeEditor) refresh() {
	if e.browse == nil {
		return
	}
	mode := e.mode.CurrentIndex()
	e.path.SetReadOnly(mode != transferHomeCustom)
	e.browse.SetEnabled(mode == transferHomeCustom)
	switch mode {
	case transferHomeIndependent:
		_ = e.path.SetText(e.independent())
	case transferHomeProject:
		_ = e.path.SetText(e.project())
	case transferHomeCustom:
		_ = e.path.SetText(e.custom)
	}
}

func (e *transferHomeEditor) selected() (string, bool) {
	if e.mode.CurrentIndex() == transferHomeIndependent {
		return "", true
	}
	path := strings.TrimSpace(e.path.Text())
	return path, filepath.IsAbs(path)
}

func (a *app) transferHomeField(dlg **walk.Dialog, e *transferHomeEditor, initialMode int) d.Composite {
	return d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{
		d.ComboBox{AssignTo: &e.mode, Model: []string{
			a.tr("独立目录", "Separate folder", "専用フォルダー"),
			a.tr("项目目录", "Project folder", "プロジェクトフォルダー"),
			a.tr("自定义", "Custom", "カスタム"),
		}, CurrentIndex: initialMode, OnCurrentIndexChanged: e.refresh},
		d.LineEdit{AssignTo: &e.path, StretchFactor: 1, OnTextChanged: func() {
			_ = e.path.SetToolTipText(e.path.Text())
			if e.mode.CurrentIndex() == transferHomeCustom {
				e.custom = e.path.Text()
			}
		}},
		d.PushButton{AssignTo: &e.browse, Text: "…", ToolTipText: a.t("folder"), MinSize: d.Size{Width: 36}, OnClicked: func() {
			initial := e.path.Text()
			if !settings.Exists(initial) {
				initial = e.project()
			}
			if !settings.Exists(initial) {
				initial = a.s.Root
			}
			picker := walk.FileDialog{Title: a.t("folder"), InitialDirPath: initial}
			if chosen, err := picker.ShowBrowseFolder(*dlg); err != nil {
				a.fail(err)
			} else if chosen {
				_ = e.path.SetText(picker.FilePath)
			}
		}},
	}}
}

func (a *app) validateTransferHome(dlg *walk.Dialog, e *transferHomeEditor) (string, bool) {
	path, valid := e.selected()
	if !valid {
		walk.MsgBox(dlg, a.t("error"), a.tr("请填写上传目录的完整路径。", "Enter the full path to the upload folder.", "アップロード先の完全なパスを入力してください。"), walk.MsgBoxOK)
	}
	return path, valid
}

// A project can start the service and then return directly to account creation.
func (a *app) fileTransfer(afterStart func()) {
	o, err := a.r.TransferOptions()
	if err != nil {
		a.fail(err)
		return
	}
	running := a.r.Alive(engine.TransferService)
	installed := settings.Exists(a.r.TransferComponent())
	ready := a.r.TransferListening(o)
	var state statusBadge
	var dlg *walk.Dialog
	var sftp, ftp, ftps, admin, first, last *walk.NumberEdit
	var lan, enableFTP, enableFTPS *walk.CheckBox
	var cert, key, passiveHost *walk.LineEdit
	var closeButton *walk.PushButton
	action := ""
	accept := func(name string) {
		o.SFTPPort, o.FTPPort, o.FTPSPort, o.AdminPort = int(sftp.Value()), int(ftp.Value()), int(ftps.Value()), int(admin.Value())
		o.PassiveStart, o.PassiveEnd = int(first.Value()), int(last.Value())
		o.LAN, o.FTP, o.FTPS = lan.Checked(), enableFTP.Checked(), enableFTPS.Checked()
		o.Certificate, o.Key, o.PassiveHost = strings.TrimSpace(cert.Text()), strings.TrimSpace(key.Text()), strings.TrimSpace(passiveHost.Text())
		action = name
		dlg.Accept()
	}
	port := func(target **walk.NumberEdit, value int) d.NumberEdit {
		return d.NumberEdit{AssignTo: target, Value: float64(value), MinValue: 1, MaxValue: 65535, Decimals: 0, Enabled: !running}
	}
	file := func(target **walk.LineEdit, value string) d.Composite {
		return d.Composite{Layout: d.HBox{MarginsZero: true}, Children: []d.Widget{
			d.LineEdit{AssignTo: target, Text: value, ReadOnly: running},
			d.PushButton{Text: "…", Enabled: !running, OnClicked: func() {
				picker := walk.FileDialog{FilePath: (*target).Text(), Filter: "PEM (*.pem;*.crt;*.key)|*.pem;*.crt;*.key|*.*|*.*"}
				if chosen, err := picker.ShowOpen(dlg); err == nil && chosen {
					_ = (*target).SetText(picker.FilePath)
				} else if err != nil {
					a.fail(err)
				}
			}},
		}}
	}
	startStop := d.PushButton{Text: a.t("startService"), Enabled: installed, OnClicked: func() { accept("start") }}
	if running {
		startStop = d.PushButton{Text: a.t("stopService"), OnClicked: func() { accept("stop") }}
	}
	children := []d.Widget{
		state.widget(),
		d.CheckBox{AssignTo: &lan, Checked: o.LAN, Enabled: !running, Text: a.tr("允许网络访问（默认仅本机）", "Allow network access (local only by default)", "ネットワークからの接続を許可（既定はローカル限定）")},
		d.Composite{Layout: d.Grid{Columns: 2, MarginsZero: true, Spacing: 8}, Children: []d.Widget{
			d.Label{Text: "SFTP " + a.tr("端口", "port", "ポート")}, port(&sftp, o.SFTPPort),
			d.Label{Text: a.tr("本机管理端口", "Local management port", "ローカル管理ポート")}, port(&admin, o.AdminPort),
			d.CheckBox{AssignTo: &enableFTP, Checked: o.FTP, Enabled: !running, Text: a.tr("启用普通 FTP（不加密）", "Enable unencrypted FTP", "暗号化なしの FTP を有効にする")}, port(&ftp, o.FTPPort),
			d.CheckBox{AssignTo: &enableFTPS, Checked: o.FTPS, Enabled: !running, Text: a.tr("启用显式 FTPS", "Enable explicit FTPS", "明示的な FTPS を有効にする")}, port(&ftps, o.FTPSPort),
			d.Label{Text: a.tr("被动端口范围", "Passive port range", "パッシブポート範囲")}, d.Composite{Layout: d.HBox{MarginsZero: true}, Children: []d.Widget{port(&first, o.PassiveStart), d.Label{Text: "–"}, port(&last, o.PassiveEnd)}},
			d.Label{Text: a.tr("被动模式外部地址（可选）", "Passive mode external address (optional)", "パッシブモードの外部アドレス（任意）")}, d.LineEdit{AssignTo: &passiveHost, Text: o.PassiveHost, ReadOnly: running},
			d.Label{Text: a.tr("FTPS 证书（PEM）", "FTPS certificate (PEM)", "FTPS 証明書（PEM）")}, file(&cert, o.Certificate),
			d.Label{Text: a.tr("FTPS 私钥（PEM）", "FTPS private key (PEM)", "FTPS 秘密鍵（PEM）")}, file(&key, o.Key),
		}},
	}
	children = append(children, d.LinkLabel{Text: a.tr(
		"文件传输由 Nicola Murino 和贡献者开发的 <a>SFTPGo</a> 提供。",
		"File transfer uses <a>SFTPGo</a> by Nicola Murino and contributors.",
		"ファイル転送には Nicola Murino と貢献者による <a>SFTPGo</a> を使用します。"),
		OnLinkActivated: func(link *walk.LinkLabelLink) { a.fail(platform.Open(engine.TransferSource)) },
	})
	if !installed {
		children = append(children, d.Label{Text: a.tr("将官方 Windows Portable 版解压到以下目录。", "Extract the official Windows Portable release to this folder.", "公式 Windows Portable 版を次のフォルダーに展開してください。")},
			d.LineEdit{Text: a.r.Path("soft", engine.TransferService), ReadOnly: true},
			d.PushButton{Text: a.tr("打开官方下载页", "Open official download page", "公式ダウンロードページ"), OnClicked: func() {
				a.fail(platform.Open(engine.TransferSource + "/releases/latest"))
			}})
	}
	children = append(children, d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{
		startStop,
		d.PushButton{Text: a.tr("管理账号", "Manage accounts", "アカウント管理"), Enabled: running, OnClicked: func() { accept("accounts") }},
		d.PushButton{Text: a.t("logs"), OnClicked: func() { a.fail(platform.Open(a.r.Path("logs"))) }},
		d.HSpacer{},
		a.dialogButton(&closeButton, a.tr("关闭", "Close", "閉じる"), func() { dlg.Cancel() }),
	}})
	result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.transferTitle(), MinSize: d.Size{Width: 650, Height: 430},
		Layout: d.VBox{Margins: dialogMargins, Spacing: 12}, CancelButton: &closeButton, Children: children}, func() {
		a.paintBadge(&state, a.statusText(ready), ready)
	})
	a.fail(err)
	if result != walk.DlgCmdOK {
		return
	}
	switch action {
	case "start":
		a.work(func() error { return a.r.StartTransfer(context.Background(), o) }, func() {
			if afterStart != nil {
				afterStart()
			} else {
				a.fileTransfer(nil)
			}
		})
	case "stop":
		a.work(func() error { return a.r.StopTransfer(context.Background()) }, func() { a.fileTransfer(nil) })
	case "accounts":
		a.transferAccounts()
	}
}

func (a *app) transferAccounts() {
	var accounts []engine.TransferAccount
	a.work(func() error {
		var err error
		accounts, err = a.r.TransferAccounts(context.Background())
		return err
	}, func() {
		var dlg *walk.Dialog
		var list *walk.ListBox
		var closeButton *walk.PushButton
		var chosen *engine.TransferAccount
		labels := make([]string, len(accounts))
		for i, item := range accounts {
			state := "●"
			if item.Status == 0 {
				state = "○"
			}
			labels[i] = fmt.Sprintf("%s %s   —   %s", state, item.Username, item.Home)
		}
		edit := func() {
			if index := list.CurrentIndex(); index >= 0 && index < len(accounts) {
				chosen = &accounts[index]
				dlg.Accept()
			}
		}
		result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.tr("传输账号", "Transfer accounts", "転送アカウント"),
			MinSize: d.Size{Width: 680, Height: 340}, Layout: d.VBox{Margins: dialogMargins, Spacing: 12}, CancelButton: &closeButton,
			Children: []d.Widget{
				d.ListBox{AssignTo: &list, Model: labels, OnItemActivated: edit},
				d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{
					d.PushButton{Text: a.tr("新增账号", "Add account", "アカウント追加"), Enabled: len(a.s.Sites) > 0, OnClicked: func() { dlg.Accept() }},
					d.PushButton{Text: a.tr("编辑账号", "Edit account", "アカウント編集"), Enabled: len(accounts) > 0, OnClicked: edit},
					d.PushButton{Text: a.tr("打开传输目录", "Open transfer folder", "転送フォルダーを開く"), Enabled: len(accounts) > 0, OnClicked: func() {
						if index := list.CurrentIndex(); index >= 0 && index < len(accounts) {
							a.fail(platform.Open(accounts[index].Home))
						}
					}},
					d.HSpacer{},
					a.dialogButton(&closeButton, a.tr("关闭", "Close", "閉じる"), func() { dlg.Cancel() }),
				}},
			}})
		a.fail(err)
		if result == walk.DlgCmdOK {
			a.transferAccount("", chosen)
		}
	})
}

func (a *app) transferAccount(projectID string, existing *engine.TransferAccount) {
	var dlg *walk.Dialog
	var project *walk.ComboBox
	var username, password *walk.LineEdit
	var keys *walk.TextEdit
	var write, enabled, showPassword *walk.CheckBox
	var ok, cancel *walk.PushButton
	var account engine.TransferAccount
	var home transferHomeEditor
	initialWrite := false
	if existing != nil {
		account = *existing
		for _, permission := range account.Permissions["/"] {
			if permission == "upload" || permission == "*" {
				initialWrite = true
			}
		}
	}
	sites := a.s.Sites
	labels := make([]string, 0, len(sites))
	index := -1
	if existing == nil && projectID == "" && len(sites) > 0 {
		index = 0
	}
	for i, s := range sites {
		labels = append(labels, s.Domain)
		if s.ID == projectID {
			index = i
			if existing == nil {
				account.Username = s.ID
			}
		}
		if existing != nil && (existing.Project == s.ID || existing.Project == "" && strings.EqualFold(filepath.Clean(a.r.TransferProjectDirectory(s)), filepath.Clean(existing.Home))) {
			index = i
		}
	}
	selectedSite := func() *settings.Site {
		if i := project.CurrentIndex(); i >= 0 && i < len(sites) {
			return sites[i]
		}
		return nil
	}
	home.independent = func() string {
		if site := selectedSite(); site != nil {
			return a.r.TransferProjectDirectory(site)
		}
		return ""
	}
	home.project = func() string {
		if site := selectedSite(); site != nil {
			return site.Directory
		}
		return ""
	}
	initialHome := transferHomeIndependent
	if existing != nil {
		home.custom = existing.Home
		switch {
		case index < 0:
			initialHome = transferHomeCustom
		case strings.EqualFold(filepath.Clean(existing.Home), filepath.Clean(a.r.TransferProjectDirectory(sites[index]))):
			initialHome = transferHomeIndependent
		case strings.EqualFold(filepath.Clean(existing.Home), filepath.Clean(sites[index].Directory)):
			initialHome = transferHomeProject
		default:
			initialHome = transferHomeCustom
		}
	}
	passwordLabel := a.tr("密码", "Password", "パスワード")
	if existing != nil {
		passwordLabel = a.tr("新密码（留空保留原密码）", "New password (leave blank to keep current)", "新しいパスワード（空欄で維持）")
	}
	passwordRule := a.tr("至少 8 个字符，须包含大小写字母。可使用 @!#$。", "Use at least 8 characters with uppercase and lowercase letters. You can use @!#$.", "8 文字以上で英大文字と英小文字を含めてください。@!#$ も使えます。")
	var allowWrite bool
	result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.tr("配置传输账号", "Set up transfer account", "転送アカウント設定"),
		MinSize: d.Size{Width: 650, Height: 390}, Layout: d.VBox{Margins: dialogMargins, Spacing: 12}, DefaultButton: &ok, CancelButton: &cancel,
		Children: []d.Widget{
			d.Label{Text: a.tr("关联项目", "Project", "関連プロジェクト")},
			d.ComboBox{AssignTo: &project, Model: labels, CurrentIndex: index, Enabled: projectID == "", OnCurrentIndexChanged: home.refresh},
			d.Composite{Layout: d.Grid{Columns: 2, MarginsZero: true, Spacing: 8}, Children: []d.Widget{
				d.Label{Text: a.tr("上传目录", "Upload folder", "アップロード先")}, a.transferHomeField(&dlg, &home, initialHome),
				d.Label{Text: a.tr("用户名", "Username", "ユーザー名")}, d.LineEdit{AssignTo: &username, Text: account.Username, ReadOnly: existing != nil},
				d.Label{Text: passwordLabel}, d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: 8}, Children: []d.Widget{
					d.LineEdit{AssignTo: &password, PasswordMode: true, StretchFactor: 1},
					d.PushButton{Text: a.tr("生成密码", "Generate password", "パスワードを生成"), OnClicked: func() {
						value, err := engine.GenerateTransferPassword()
						if err == nil {
							err = password.SetText(value)
						}
						a.fail(err)
					}},
				}},
			}},
			d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: 12}, Children: []d.Widget{
				d.Label{Text: passwordRule},
				d.CheckBox{AssignTo: &showPassword, Text: a.tr("显示密码", "Show password", "パスワードを表示"), OnCheckedChanged: func() {
					password.SetPasswordMode(!showPassword.Checked())
				}},
			}},
			d.Label{Text: a.tr("SFTP 公钥（每行一条；FTP / FTPS 使用密码）", "SFTP public keys (one per line). FTP and FTPS use a password.", "SFTP 公開鍵（1 行に 1 つ）。FTP / FTPS はパスワードを使用。")},
			d.TextEdit{AssignTo: &keys, MinSize: d.Size{Height: 76}, Text: strings.Join(account.PublicKeys, "\r\n"), VScroll: true},
			d.CheckBox{AssignTo: &write, Checked: initialWrite, Text: a.tr("允许上传、覆盖、重命名和删除文件", "Allow uploads, overwrites, renames and deletions", "アップロード、上書き、名前変更、削除を許可")},
			d.CheckBox{AssignTo: &enabled, Checked: existing == nil || account.Status != 0, Text: a.tr("启用账号", "Enable account", "アカウントを有効にする")},
			d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{
				d.HSpacer{}, a.dialogButton(&ok, a.t("save"), func() {
					site := selectedSite()
					if site == nil {
						walk.MsgBox(dlg, a.t("error"), a.tr("请选择项目。", "Choose a project.", "プロジェクトを選択してください。"), walk.MsgBoxOK)
						return
					}
					if err := engine.ValidateTransferPassword(password.Text()); err != nil {
						walk.MsgBox(dlg, a.t("error"), passwordRule, walk.MsgBoxOK)
						return
					}
					homePath, valid := a.validateTransferHome(dlg, &home)
					if !valid {
						return
					}
					projectID = site.ID
					account.Home = homePath
					account.Username, account.Password = strings.TrimSpace(username.Text()), password.Text()
					account.Status = 0
					if enabled.Checked() {
						account.Status = 1
					}
					account.PublicKeys = []string{}
					for _, line := range strings.Split(keys.Text(), "\n") {
						if key := strings.TrimSpace(line); key != "" {
							account.PublicKeys = append(account.PublicKeys, key)
						}
					}
					allowWrite = write.Checked()
					dlg.Accept()
				}), a.dialogButton(&cancel, a.t("cancel"), func() { dlg.Cancel() }),
			}},
		}}, home.refresh)
	a.fail(err)
	if result != walk.DlgCmdOK {
		return
	}
	a.work(func() error {
		return a.r.SaveTransferAccount(context.Background(), projectID, account, allowWrite, existing != nil)
	}, func() {
		walk.MsgBox(a.window, a.transferTitle(), a.tr("账号已保存。", "Account saved.", "アカウントを保存しました。"), walk.MsgBoxOK)
	})
}
