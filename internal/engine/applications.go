package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func applicationFolderReady(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("linked project folders are preserved; choose a regular empty project folder")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("linked project files are preserved; choose an empty project for installation")
		}
		if entry.Name() == "index.php" && !entry.IsDir() {
			b, e := os.ReadFile(filepath.Join(dir, entry.Name()))
			if e != nil {
				return e
			}
			if bytes.Equal(b, []byte(BlankPHPIndex)) {
				continue
			}
		}
		if entry.Name() == "storage" && entry.IsDir() {
			children, e := os.ReadDir(filepath.Join(dir, "storage"))
			if e != nil {
				return e
			}
			allowed := true
			for _, child := range children {
				if child.Name() != "database.sqlite" || child.IsDir() || child.Type()&os.ModeSymlink != 0 {
					allowed = false
				}
			}
			if allowed {
				continue
			}
		}
		return fmt.Errorf("project contains existing files (%s); application installation requires an empty project and will not overwrite them", entry.Name())
	}
	return nil
}
func (r *Runtime) applicationDatabaseReady(ctx context.Context, s *settings.Site) error {
	if s.Database == "sqlite" {
		path := filepath.Join(s.Directory, "storage", "database.sqlite")
		if !settings.Exists(path) {
			return nil
		}
		out, e := Run(ctx, r.Path("soft", "php", r.InternalPHP(), "php.exe"), "", "-c", r.Path("soft", "php", r.InternalPHP(), "php.ini"), "-r", `$db=new SQLite3($argv[1],SQLITE3_OPEN_READONLY);echo $db->querySingle("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'");`, path)
		if e != nil {
			return e
		}
		if strings.TrimSpace(out) != "0" {
			return errors.New("project database already contains tables; existing data is preserved")
		}
		return nil
	}
	if !settings.OneOf(s.Database, "mysql80", "mysql57") {
		return errors.New("select a MySQL or SQLite project before installing an application")
	}
	if e := r.startDatabase(ctx, s.Database); e != nil {
		return e
	}
	out, e := r.query(ctx, s.Database, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema="+sqlText(s.DatabaseName)+";", r.Settings.MySQLUser, r.Settings.DatabasePassword(s.Database))
	if e != nil {
		return e
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return errors.New("could not inspect project database")
	}
	count, e := strconv.Atoi(fields[len(fields)-1])
	if e != nil || count != 0 {
		return errors.New("project database already contains tables; existing data is preserved")
	}
	return nil
}

// InstallApplication adds an application after project creation. Existing content
// is never overwritten; even the generated blank scaffold is kept as a sibling backup.
func (r *Runtime) InstallApplication(ctx context.Context, s *settings.Site, kind string) error {
	if !settings.OneOf(kind, "yikaicms", "wordpress") {
		return errors.New("choose YikaiCMS or WordPress")
	}
	if !s.UsesPHP() {
		return errors.New("enable PHP in project settings before installing an application")
	}
	if kind == "wordpress" && !settings.OneOf(s.Database, "mysql80", "mysql57") {
		return errors.New("WordPress requires a MySQL project")
	}
	if kind == "yikaicms" && s.PHP == "8.0" {
		return errors.New("YikaiCMS requires PHP 8.2 or later")
	}
	product, _ := DetectVersion(s.Directory)
	if product != "" {
		if product == "YikaiCMS" && kind == "yikaicms" || product == "WordPress" && kind == "wordpress" {
			if s.Template != kind {
				s.Template = kind
				if err := r.Settings.Save(); err != nil {
					return err
				}
			}
		}
		if product == "YikaiCMS" && kind == "yikaicms" {
			return r.InstallCMS(ctx, s)
		}
		if product == "WordPress" && kind == "wordpress" {
			return r.StartSite(ctx, s)
		}
		return errors.New("another application already exists in this project; existing files are preserved")
	}
	if e := applicationFolderReady(s.Directory); e != nil {
		return e
	}
	if e := r.applicationDatabaseReady(ctx, s); e != nil {
		return e
	}
	source, e := r.Package(ctx, kind, false)
	if e != nil {
		return e
	}
	stage, e := os.MkdirTemp(filepath.Dir(s.Directory), ".yikai-install-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	if e = CopyTree(source, stage); e != nil {
		return e
	}
	if kind == "wordpress" {
		o := CreateOptions{Database: s.Database, DatabaseName: s.DatabaseName}
		if s.DatabaseUser != nil {
			o.DatabaseUser = *s.DatabaseUser
		}
		if s.DatabasePassword != nil {
			o.DatabasePassword = *s.DatabasePassword
		}
		if e = r.wordPressConfig(stage, o); e != nil {
			return e
		}
	}
	// Recheck after the download, before changing either files or runtime state.
	if e = applicationFolderReady(s.Directory); e != nil {
		return e
	}
	if e = r.applicationDatabaseReady(ctx, s); e != nil {
		return e
	}
	if e = settings.Backup(r.Settings.Path(), r.Settings.Root); e != nil {
		return e
	}
	old := *s
	if s.Enabled {
		if e = r.StopSite(ctx, s); e != nil {
			return e
		}
	}
	backup := s.Directory + ".before-install-" + time.Now().Format("20060102-150405.000000000")
	if e = os.Rename(s.Directory, backup); e != nil {
		*s = old
		_ = r.Settings.Save()
		return e
	}
	if e = os.Rename(stage, s.Directory); e != nil {
		rollback := os.Rename(backup, s.Directory)
		*s = old
		_ = r.Settings.Save()
		return errors.Join(e, rollback)
	}
	s.Template = kind
	s.RewriteRules = nil
	if e = r.Settings.Save(); e != nil {
		move := os.Rename(s.Directory, stage)
		rollback := os.Rename(backup, s.Directory)
		*s = old
		_ = r.Settings.Save()
		return errors.Join(e, move, rollback)
	}
	r.Log("Application files prepared: " + s.Domain + "; original scaffold saved at " + backup)
	if kind == "yikaicms" {
		return r.InstallCMS(ctx, s)
	}
	if e = r.StartSite(ctx, s); e != nil {
		return e
	}
	r.Log("WordPress is ready for its browser installation wizard: " + s.Domain)
	return nil
}
