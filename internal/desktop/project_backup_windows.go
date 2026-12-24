package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
)

type projectRow [3]string

type projectListModel struct {
	walk.TableModelBase
	rows []projectRow
}

func (m *projectListModel) RowCount() int             { return len(m.rows) }
func (m *projectListModel) Value(row, column int) any { return m.rows[row][column] }

func (a *app) updateProjectRows(system *engine.Status) {
	for i, site := range a.visible {
		status := a.statusText(system.ProjectRunning(site))
		if a.projectRows.rows[i][2] != status {
			a.projectRows.rows[i][2] = status
			a.projectRows.PublishRowChanged(i)
		}
	}
}

const backupZipFilter = "ZIP (*.zip)|*.zip"

func (a *app) backupProject() {
	a.withSite(func(site *settings.Site) {
		title := a.tr("备份项目", "Back up project", "プロジェクトのバックアップ")
		picker := walk.FileDialog{
			Title: title, Filter: backupZipFilter, InitialDirPath: a.s.Root,
			FilePath: site.Domain + "-" + time.Now().Format("20060102-150405") + ".zip",
		}
		selected, err := picker.ShowSave(a.window)
		if err != nil || !selected {
			a.fail(err)
			return
		}
		file := picker.FilePath
		if filepath.Ext(file) == "" {
			file += ".zip"
		}
		id := site.ID
		a.work(func() error {
			source, err := a.s.Find(id)
			if err != nil {
				return err
			}
			return a.r.BackupProject(context.Background(), source, file)
		}, func() {
			walk.MsgBox(a.window, title,
				a.tr("备份已保存，ZIP 内可能包含应用密码，请妥善保管。", "Backup saved. The ZIP may contain application passwords. Keep it private.", "バックアップを保存しました。ZIP にアプリのパスワードが含まれる場合があります。")+"\r\n\r\n"+file,
				walk.MsgBoxOK|walk.MsgBoxIconInformation)
		})
	})
}

func (a *app) restoreProject() {
	if a.busy {
		return
	}
	title := a.tr("恢复为新项目", "Restore as new project", "新規プロジェクトとして復元")
	picker := walk.FileDialog{Title: title, Filter: backupZipFilter, InitialDirPath: a.s.Root}
	selected, err := picker.ShowOpen(a.window)
	if err != nil || !selected {
		a.fail(err)
		return
	}
	var dialog *walk.Dialog
	var domain *walk.LineEdit
	var start, cancel *walk.PushButton
	var name string
	result, err := a.runDialog(d.Dialog{AssignTo: &dialog, Title: title, MinSize: d.Size{Width: 420}, Layout: d.VBox{Spacing: 10},
		DefaultButton: &start, CancelButton: &cancel, Children: []d.Widget{
			d.Label{Text: a.tr("新项目域名", "New project domain", "新しいプロジェクトのドメイン")},
			d.LineEdit{AssignTo: &domain, CueBanner: "restored.localhost"},
			d.Composite{Layout: d.HBox{MarginsZero: true}, Children: []d.Widget{
				d.HSpacer{},
				d.PushButton{AssignTo: &start, Text: title, OnClicked: func() {
					name = strings.TrimSpace(domain.Text())
					if name == "" {
						a.fail(errors.New(a.tr("请输入新项目域名。", "Enter a domain for the new project.", "新しいプロジェクトのドメインを入力してください。")))
						return
					}
					dialog.Accept()
				}},
				d.PushButton{AssignTo: &cancel, Text: a.t("cancel"), OnClicked: func() { dialog.Cancel() }},
			}},
		}})
	if err != nil || result != walk.DlgCmdOK {
		a.fail(err)
		return
	}
	var restored engine.ProjectRestore
	a.work(func() error {
		var err error
		restored, err = a.r.RestoreProject(context.Background(), picker.FilePath, name)
		return err
	}, func() {
		_ = a.search.SetText("")
		a.stars.SetChecked(false)
		a.refreshList(restored.Site.ID)
		message := a.tr("新项目已恢复，当前为停用状态。", "The new project was restored and is disabled.", "新しいプロジェクトを復元しました。現在は無効です。")
		if restored.ManualConfig {
			message += "\r\n" + a.tr("启动前请将应用的数据库连接改到新项目。", "Point the application at the new database before starting.", "起動前にアプリの接続先を新しいデータベースに変更してください。")
		}
		walk.MsgBox(a.window, title, message+"\r\n\r\n"+restored.Site.Domain+"\r\n"+restored.Site.Directory,
			walk.MsgBoxOK|walk.MsgBoxIconInformation)
	})
}
