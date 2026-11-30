package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
)

type SyncResult struct {
	Updated []string `json:"updated"`
	Manual  []string `json:"manual"`
}

func (r *Runtime) syncDatabases(ctx context.Context, request map[string]any) (SyncResult, error) {
	var result SyncResult
	request["backup"] = r.Path("backups", "database-sync-"+time.Now().Format("20060102-150405.000000000"))
	err := r.helper(ctx, "go-root-config-sync.php", request, &result, true)
	return result, err
}
func (r *Runtime) setDBPort(kind string, port int, pinned bool) {
	if kind == "mysql57" {
		r.Settings.MySQL57Port = port
		r.Settings.MySQL57PortPinned = pinned
	} else {
		r.Settings.MySQL80Port = port
		r.Settings.MySQL80PortPinned = pinned
	}
}
func (r *Runtime) ChangeDatabasePort(ctx context.Context, kind string, port int) (SyncResult, error) {
	result := SyncResult{}
	if !settings.OneOf(kind, "mysql57", "mysql80") {
		return result, errors.New("unsupported database engine")
	}
	if port < 1 || port > 65535 {
		return result, errors.New("database port: 1-65535")
	}
	old := r.Settings.DatabasePort(kind)
	if old == port {
		return result, nil
	}
	if err := checkPortFree(port); err != nil {
		return result, err
	}
	other := "mysql57"
	if kind == other {
		other = "mysql80"
	}
	for _, p := range []int{r.Settings.DatabasePort(other), r.Settings.DBManagerPort, r.Settings.DBFastCGIPort, r.Settings.SharedHTTPPort} {
		if port == p {
			return result, errors.New("port belongs to another panel service")
		}
	}
	for _, s := range r.Settings.Sites {
		if s.HTTPPort == port || s.HTTPS && s.HTTPSPort == port {
			return result, errors.New("port belongs to a project")
		}
	}
	for _, ports := range r.Settings.PHPPools {
		for _, p := range ports {
			if p == port {
				return result, errors.New("port belongs to PHP")
			}
		}
	}
	if err := r.EnsureTools(); err != nil {
		return result, err
	}
	if err := settings.Backup(r.Settings.Path(), r.Settings.Root); err != nil {
		return result, err
	}
	wasRunning := r.Alive(kind)
	oldPinned := r.Settings.MySQL80PortPinned
	if kind == "mysql57" {
		oldPinned = r.Settings.MySQL57PortPinned
	}
	if wasRunning {
		if err := r.stopProcess(ctx, kind); err != nil {
			return result, err
		}
	}
	r.setDBPort(kind, port, true)
	if err := r.Settings.Save(); err != nil {
		r.setDBPort(kind, old, oldPinned)
		if wasRunning {
			_ = r.startDatabase(ctx, kind)
		}
		return result, err
	}
	if !settings.Exists(r.Path("data", kind, "mysql")) {
		return result, nil
	}
	if err := r.startDatabase(ctx, kind); err != nil {
		_ = r.stopProcess(ctx, kind)
		r.setDBPort(kind, old, oldPinned)
		_ = r.Settings.Save()
		if wasRunning {
			err = errors.Join(err, r.startDatabase(ctx, kind))
		}
		return result, err
	}
	synced, err := r.syncDatabases(ctx, map[string]any{"engine": kind, "oldPort": old, "port": port})
	if err != nil {
		r.Log("Database port changed; some project connections require review")
		for _, s := range r.Settings.Sites {
			if s.Database == kind {
				result.Manual = append(result.Manual, s.Domain)
			}
		}
	} else {
		result = synced
	}
	if !wasRunning {
		if e := r.stopProcess(ctx, kind); e != nil {
			return result, e
		}
	}
	r.Log(fmt.Sprintf("%s port changed: %d → %d", kind, old, port))
	return result, nil
}
func (r *Runtime) ResetRootPassword(ctx context.Context, kind, password string) (SyncResult, error) {
	result := SyncResult{}
	if !settings.OneOf(kind, "mysql57", "mysql80") {
		return result, errors.New("unsupported database engine")
	}
	if password == "" {
		password = r.Settings.DatabasePassword(kind)
	}
	if len(password) > 128 || strings.IndexFunc(password, unicode.IsControl) >= 0 {
		return result, errors.New("use 1-128 password characters without control characters")
	}
	if !settings.Exists(r.Path("data", kind, "mysql")) {
		return result, errors.New("start this MySQL version once before resetting its password")
	}
	if err := r.EnsureTools(); err != nil {
		return result, err
	}
	if err := settings.Backup(r.Settings.Path(), r.Settings.Root); err != nil {
		return result, err
	}
	wasRunning := r.Alive(kind)
	if !wasRunning {
		if err := checkPortFree(r.Settings.DatabasePort(kind)); err != nil {
			return result, err
		}
	} else {
		if err := platform.SignalDatabaseShutdown(r.PID(kind)); err != nil {
			return result, err
		}
		deadline := time.Now().Add(45 * time.Second)
		for r.Alive(kind) {
			if time.Now().After(deadline) {
				return result, errors.New("MySQL did not stop cleanly")
			}
			select {
			case <-ctx.Done():
				return result, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	ini := r.Path("config", "panel-"+kind+".ini")
	if !settings.Exists(ini) {
		return result, errors.New("database configuration is missing")
	}
	f, err := os.CreateTemp(r.Path("temp"), "root-reset-*.sql")
	if err != nil {
		return result, err
	}
	sqlFile := f.Name()
	_ = f.Close()
	defer os.Remove(sqlFile)
	if err = settings.AtomicWrite(sqlFile, []byte("SET NAMES utf8mb4;\nALTER USER 'root'@'localhost' IDENTIFIED BY "+sqlText(password)+";\n"), 0600); err != nil {
		return result, err
	}
	exe := r.Path("soft", "mysql", settings.DatabaseVersion(kind), "bin", "mysqld.exe")
	if err = r.start(kind, exe, "--defaults-file="+ini, "--init-file="+sqlFile); err != nil {
		return result, err
	}
	if err = r.waitPort(ctx, kind, r.Settings.DatabasePort(kind)); err != nil {
		return result, err
	}
	if _, err = r.query(ctx, kind, "SELECT 1;", "root", password); err != nil {
		return result, err
	}
	oldPassword := r.Settings.DatabasePassword(kind)
	oldPtr := r.Settings.MySQL80Password
	if kind == "mysql57" {
		oldPtr = r.Settings.MySQL57Password
		r.Settings.MySQL57Password = &password
	} else {
		r.Settings.MySQL80Password = &password
	}
	if err = r.Settings.Save(); err != nil {
		_, rollback := r.query(ctx, kind, "ALTER USER 'root'@'localhost' IDENTIFIED BY "+sqlText(oldPassword)+";", "root", password)
		if kind == "mysql57" {
			r.Settings.MySQL57Password = oldPtr
		} else {
			r.Settings.MySQL80Password = oldPtr
		}
		return result, errors.Join(err, rollback)
	}
	if err = r.stopProcess(ctx, kind); err != nil {
		return result, err
	}
	_ = os.Remove(sqlFile)
	if wasRunning {
		if err = r.startDatabase(ctx, kind); err != nil {
			return result, err
		}
	}
	synced, e := r.syncDatabases(ctx, map[string]any{"engine": kind, "password": password})
	if e != nil {
		for _, s := range r.Settings.Sites {
			if s.Database == kind {
				result.Manual = append(result.Manual, s.Domain)
			}
		}
		r.Log("Root password changed; some project connections require review")
	} else {
		result = synced
	}
	r.Log("MySQL root password reset and login verified: " + kind)
	return result, nil
}
