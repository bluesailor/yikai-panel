//go:build windows

package desktop

import (
	"context"
	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
)

// installApplication installs YikaiCMS or WordPress into the selected
// project. A choice the project cannot take is shown disabled with the reason.
func (a *app) installApplication() {
	a.withSite(func(site *settings.Site) {
		var dlg *walk.Dialog
		var cms, wordpress *walk.RadioButton
		var ok, cancel *walk.PushButton
		if !site.UsesPHP() {
			walk.MsgBox(a.window, a.t("installApp"), a.tr("请先在项目设置中启用 PHP。", "Enable PHP in Project settings first.", "先にプロジェクト設定で PHP を有効にしてください。"), walk.MsgBoxOK)
			return
		}
		mysql := settings.OneOf(site.Database, "mysql80", "mysql57")
		cmsReady := site.PHP != "8.0"
		kind := "yikaicms"
		if !cmsReady {
			kind = "wordpress"
		}
		update := func() {
			cms.SetChecked(kind == "yikaicms")
			wordpress.SetChecked(kind == "wordpress")
			cms.SetEnabled(cmsReady)
			wordpress.SetEnabled(mysql)
			ok.SetEnabled(kind == "yikaicms" && cmsReady || kind == "wordpress" && mysql)
		}
		choose := func(value string) func() { return func() { kind = value; update() } }
		cmsNote := a.tr("支持 MySQL 和 SQLite，随面板提供。", "Works with MySQL and SQLite. Included with the panel.", "MySQL / SQLite 対応。パネルに同梱。")
		if !cmsReady {
			cmsNote = a.tr("需要 PHP 8.2 或更高版本，请先在项目设置中更换 PHP。", "Needs PHP 8.2 or later. Change PHP in Project settings first.", "PHP 8.2 以降が必要です。プロジェクト設定で変更してください。")
		}
		wordpressNote := a.tr("安装后在浏览器中完成 WordPress 设置。", "Finish the WordPress setup in the browser afterwards.", "インストール後、ブラウザーで WordPress の設定を完了します。")
		if !mysql {
			wordpressNote = a.tr("需要 MySQL 数据库；此项目使用 ", "Needs a MySQL database; this project uses ", "MySQL が必要です。このプロジェクトは ") + a.databaseLabel(site.Database) + a.tr("。", ".", " です。")
		}
		note := func(text string) d.Composite {
			return d.Composite{Layout: d.HBox{Margins: d.Margins{Left: 22}}, Children: []d.Widget{d.Label{Text: text, EllipsisMode: d.EllipsisEnd}}}
		}
		result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.t("installApp") + " · " + site.Domain, MinSize: d.Size{Width: 540, Height: 280}, Layout: d.VBox{Margins: dialogMargins, Spacing: 6}, DefaultButton: &ok, CancelButton: &cancel, Children: []d.Widget{
			d.RadioButton{AssignTo: &cms, Alignment: d.AlignHNearVCenter, Text: "YikaiCMS", OnClicked: choose("yikaicms")}, note(cmsNote),
			d.VSpacer{Size: 6},
			d.RadioButton{AssignTo: &wordpress, Alignment: d.AlignHNearVCenter, Text: "WordPress", OnClicked: choose("wordpress")}, note(wordpressNote),
			d.VSpacer{Size: 6},
			d.Label{Text: a.tr("项目中已有的文件会保留，不会被覆盖。", "Files already in the project are kept, never overwritten.", "既存のファイルは保持され、上書きされません。"), EllipsisMode: d.EllipsisEnd},
			d.VSpacer{},
			d.Composite{Layout: d.HBox{MarginsZero: true, Spacing: gap}, Children: []d.Widget{d.HSpacer{}, a.dialogButton(&ok, a.tr("安装", "Install", "インストール"), func() { dlg.Accept() }), a.dialogButton(&cancel, a.t("cancel"), func() { dlg.Cancel() })}},
		}}, update)
		a.fail(err)
		if result != walk.DlgCmdOK {
			return
		}
		id := site.ID
		destination := ""
		a.work(func() error {
			current, e := a.s.Find(id)
			if e != nil {
				return e
			}
			if e = a.r.InstallApplication(context.Background(), current, kind); e != nil {
				return e
			}
			if kind == "wordpress" {
				destination = a.r.SiteURL(current) + "wp-admin/install.php"
			}
			return nil
		}, func() {
			if destination != "" {
				a.fail(platform.Open(destination))
			}
		})
	})
}
