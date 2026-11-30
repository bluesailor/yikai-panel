//go:build windows

package desktop

import (
	"context"
	"fmt"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
)

func (a *app) tr(zh, en, ja string) string {
	if a.s.Language == "en" {
		return en
	}
	if a.s.Language == "ja" {
		return ja
	}
	return zh
}
func (a *app) databaseSettings() {
	var dlg *walk.Dialog
	var kind *walk.ComboBox
	var port *walk.NumberEdit
	var password *walk.LineEdit
	var cancel *walk.PushButton
	action := ""
	var engineKind, newPassword string
	var newPort int
	capture := func() {
		engineKind, newPort, newPassword = choiceValue(kind, []string{"mysql80", "mysql57"}), int(port.Value()), password.Text()
	}
	result, err := a.runDialog(d.Dialog{AssignTo: &dlg, Title: a.tr("MySQL 端口和密码", "MySQL port and password", "MySQL ポートとパスワード"), MinSize: d.Size{Width: 500, Height: 330}, Layout: d.VBox{Spacing: 12}, CancelButton: &cancel, Children: []d.Widget{
		d.ComboBox{AssignTo: &kind, Model: []string{"MySQL 8.0", "MySQL 5.7"}, CurrentIndex: 0, OnCurrentIndexChanged: func() {
			if port != nil {
				_ = port.SetValue(float64(a.s.DatabasePort(choiceValue(kind, []string{"mysql80", "mysql57"}))))
			}
		}},
		d.Label{Text: a.tr("端口", "Port", "ポート")}, d.NumberEdit{AssignTo: &port, MinValue: 1, MaxValue: 65535, Value: float64(a.s.MySQL80Port), Decimals: 0}, d.PushButton{Text: a.tr("修改端口并同步站点", "Change port and sync sites", "ポート変更とサイト同期"), OnClicked: func() { action = "port"; capture(); dlg.Accept() }},
		d.Label{Text: a.tr("新 root 密码（留空恢复为面板配置中的密码）", "New root password (blank: restore configured password)", "新 root パスワード（空欄：設定値を復元）")}, d.LineEdit{AssignTo: &password, PasswordMode: true}, d.PushButton{Text: a.tr("重置并验证 root 密码", "Reset and verify root password", "root パスワード再設定と検証"), OnClicked: func() {
			if walk.MsgBox(dlg, a.t("config"), a.tr("将正常停止此 MySQL，重设 root 密码，并尝试同步已识别站点的连接信息。继续？", "Cleanly stop this MySQL, reset root password and sync recognized site connections?", "MySQL を正常停止し、root パスワードを再設定して接続情報を同期しますか？"), walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) == walk.DlgCmdYes {
				action = "password"
				capture()
				dlg.Accept()
			}
		}}, d.PushButton{AssignTo: &cancel, Text: a.t("cancel"), OnClicked: func() { dlg.Cancel() }},
	}})
	a.fail(err)
	if result != walk.DlgCmdOK {
		return
	}

	a.work(func() error {
		var result engine.SyncResult
		var e error
		if action == "port" {
			result, e = a.r.ChangeDatabasePort(context.Background(), engineKind, newPort)
		} else {
			result, e = a.r.ResetRootPassword(context.Background(), engineKind, newPassword)
		}
		if e == nil {
			a.r.Log(fmt.Sprintf("updated=%d manual=%d", len(result.Updated), len(result.Manual)))
			for _, domain := range result.Manual {
				a.r.Log("Review database connection: " + domain)
			}
		}
		return e
	})
}
