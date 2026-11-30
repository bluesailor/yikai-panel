//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/desktop"
	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/migrate"
	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/bluesailor/yikai-panel/internal/version"
)

type arguments struct {
	values      map[string]string
	flags       map[string]bool
	positionals []string
}

func parse(args []string) (arguments, error) {
	a := arguments{values: map[string]string{}, flags: map[string]bool{}}
	bools := map[string]bool{}
	for _, key := range []string{"help", "version", "start", "stop", "reload", "ports", "status", "sync-hosts", "scan-sites", "include-plain", "no-autostart", "no-auto-install", "renew", "trust-ca", "follow-version", "migrate-inventory", "migrate-legacy", "migrate-rollback", "restore-data", "no-auto-rollback", "no-launch", "shutdown"} {
		bools[key] = true
	}
	values := map[string]bool{}
	values["backup-project"], values["restore-project"], values["archive"] = true, true, true
	for _, key := range []string{"phase", "data-backup", "backup", "log", "incoming", "root", "out", "language", "start-site", "stop-site", "web-server", "service", "action", "create-site", "php", "database", "template", "directory", "title", "db-name", "db-user", "db-password", "http-port", "https", "source", "cert", "key", "lan-access", "config-check", "config-save", "input", "php-extensions", "enable", "disable", "site", "rewrite", "check-update", "reset-cms-admin", "db-port", "reset-root", "new-password", "install-cms", "install-app", "application", "transfer-filesystem"} {
		values[key] = true
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			a.positionals = append(a.positionals, arg)
			continue
		}
		pair := strings.SplitN(strings.TrimPrefix(arg, "--"), "=", 2)
		key := pair[0]
		if bools[key] {
			if len(pair) > 1 {
				return a, fmt.Errorf("--%s takes no value", key)
			}
			a.flags[key] = true
			continue
		}
		if !values[key] {
			return a, fmt.Errorf("unknown option --%s", key)
		}
		if _, exists := a.values[key]; exists {
			return a, fmt.Errorf("duplicate --%s", key)
		}
		if len(pair) == 2 {
			a.values[key] = pair[1]
		} else {
			i++
			if i == len(args) || strings.HasPrefix(args[i], "--") {
				return a, fmt.Errorf("--%s requires a value", key)
			}
			a.values[key] = args[i]
		}
	}
	return a, nil
}
func (a arguments) value(key, defaultValue string) string {
	if v, ok := a.values[key]; ok {
		return v
	}
	return defaultValue
}

const help = `Yikai Panel ` + version.Number + ` (Windows desktop)
  YikaiPanel-Go.exe [--root DIRECTORY]
  --status | --ports [--out FILE]       Read-only diagnostics
  --start | --stop | --reload
  --start-site ID | --stop-site ID
  --service web|php|php8.4|php8.5|php8.6|mysql80|mysql57|dbpage|sftpgo --action start|stop|restart
  --create-site NAME [--template php|import]
      [--php 8.4|8.5|8.6|none] [--database mysql80|mysql57|sqlite|none]
      [--directory DIRECTORY] [--title TITLE] [--http-port PORT]
      [--db-name NAME --db-user USER --db-password PASSWORD] [--no-auto-install]
  --scan-sites [--directory DIRECTORY] [--include-plain]
  --https ID on|off [--source auto|custom --cert FILE --key FILE] [--renew]
  --trust-ca                         Trust local CA (explicit action)
  --sync-hosts                       Requires elevated permissions for hosts
  --web-server nginx|apache | --lan-access on|off
  --php-extensions VERSION [--site ID] [--enable a,b] [--disable c,d]
  --config-check KEY --input FILE | --config-save KEY --input FILE
  --rewrite ID --input FILE          Empty file restores default rules
  --check-update ID | --reset-cms-admin ID
  --install-cms ID
  --install-app ID --application yikaicms|wordpress
  --db-port mysql80|mysql57 PORT
  --reset-root mysql80|mysql57 [--new-password PASSWORD]
  --migrate-inventory [--out FILE]   Read-only report for moving from the .NET panel
  --migrate-legacy [--phase all|prepare|finish] [--data-backup copy|none]
      [--no-auto-rollback] [--no-launch]
                                     Back up, stop, hand over to this panel, verify
  --migrate-rollback [--backup DIRECTORY] [--restore-data] [--no-launch]
                                     Return to the .NET panel kept in soft/panel
  --shutdown                         Stop services and close panel windows

`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) == 1 {
			ShowError(err.Error())
		}
		os.Exit(1)
	}
}
func run(args []string) error {
	a, err := parse(args)
	if err != nil {
		return err
	}
	if a.flags["help"] {
		fmt.Print(help)
		return nil
	}
	if a.flags["version"] {
		fmt.Println(version.Product, version.Number)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	root := a.value("root", filepath.Join(filepath.Dir(exe), "..", ".."))
	if handled, err := runMigration(a, root); handled {
		return err
	}
	s, err := settings.Load(root)
	if err != nil {
		return err
	}
	if lang := a.values["language"]; lang != "" {
		if !settings.OneOf(lang, "zh", "en", "ja") {
			return errors.New("invalid language")
		}
		s.Language = lang
	}
	r := engine.New(s)
	if value := a.values["transfer-filesystem"]; value != "" {
		port, err := strconv.Atoi(value)
		if err != nil {
			return err
		}
		return r.RunTransferFilesystem(port)
	}
	r.Progress = func(text string) { fmt.Println(text) }
	if err = r.Adopt(); err != nil {
		return err
	}
	ctx := context.Background()
	write := func(text string) error {
		fmt.Print(text)
		if out := a.values["out"]; out != "" {
			return settings.AtomicWrite(out, []byte(text), 0600)
		}
		return nil
	}
	if a.flags["ports"] {
		return write(r.PortReport())
	}
	if a.flags["status"] {
		b, e := json.MarshalIndent(r.Processes(), "", "  ")
		if e != nil {
			return e
		}
		return write(string(b) + "\n")
	}
	mutate := false
	for key := range a.flags {
		if settings.OneOf(key, "start", "stop", "reload", "scan-sites", "sync-hosts", "trust-ca") {
			mutate = true
		}
	}
	for key := range a.values {
		if !settings.OneOf(key, "root", "out", "language") {
			mutate = true
		}
	}
	if mutate {
		return r.Operation(func() error {
			if id := a.values["backup-project"]; id != "" {
				site, err := s.Find(id)
				if err != nil {
					return err
				}
				if a.values["archive"] == "" {
					return errors.New("--backup-project SITE --archive FILE.zip")
				}
				return r.BackupProject(ctx, site, a.values["archive"])
			}
			if name := a.values["restore-project"]; name != "" {
				if a.values["archive"] == "" {
					return errors.New("--restore-project NEW_DOMAIN --archive FILE.zip")
				}
				result, err := r.RestoreProject(ctx, a.values["archive"], name)
				if err == nil {
					fmt.Printf("restored %s; disabled; manual database setup=%t\n", result.Site.Domain, result.ManualConfig)
				}
				return err
			}
			if a.flags["start"] {
				return r.StartEnvironment(ctx)
			}
			if a.flags["stop"] {
				return r.Stop(ctx)
			}
			if a.flags["reload"] {
				return r.Reload(ctx)
			}
			if a.flags["sync-hosts"] {
				return r.SyncHosts()
			}
			if a.flags["trust-ca"] {
				return r.TrustCA(ctx)
			}
			if kind := a.values["db-port"]; kind != "" {
				if len(a.positionals) != 1 {
					return errors.New("--db-port mysql80|mysql57 PORT")
				}
				port, e := strconv.Atoi(a.positionals[0])
				if e != nil {
					return e
				}
				result, e := r.ChangeDatabasePort(ctx, kind, port)
				if e == nil {
					fmt.Printf("port=%d updated=%d manual=%d\n", port, len(result.Updated), len(result.Manual))
				}
				return e
			}
			if kind := a.values["reset-root"]; kind != "" {
				result, e := r.ResetRootPassword(ctx, kind, a.values["new-password"])
				if e == nil {
					fmt.Printf("root password verified; updated=%d manual=%d\n", len(result.Updated), len(result.Manual))
				}
				return e
			}
			if id := a.value("start-site", a.values["stop-site"]); id != "" {
				site, e := s.Find(id)
				if e != nil {
					return e
				}
				if a.values["start-site"] != "" {
					return r.StartSite(ctx, site)
				}
				return r.StopSite(ctx, site)
			}
			if service := a.values["service"]; service != "" {
				return r.Service(ctx, service, a.values["action"])
			}
			if name := a.values["create-site"]; name != "" {
				port := 0
				if v := a.values["http-port"]; v != "" {
					var e error
					port, e = strconv.Atoi(v)
					if e != nil || port < 1 || port > 65535 {
						return errors.New("--http-port: 1-65535")
					}
				}
				site, e := r.Create(ctx, engine.CreateOptions{Name: name, Title: a.values["title"], PHP: a.value("php", s.PHPDefault), Database: a.value("database", "mysql80"), Template: a.value("template", "php"), Directory: a.values["directory"], DatabaseName: a.values["db-name"], DatabaseUser: a.values["db-user"], DatabasePassword: a.values["db-password"], HTTPPort: port, NoInstall: a.flags["no-auto-install"]})
				if site != nil {
					fmt.Println("created", site.Domain)
				}
				return e
			}
			if a.flags["scan-sites"] {
				result, e := r.Scan(ctx, a.value("directory", r.Path("wwwroot")), a.value("php", s.PHPDefault), a.flags["include-plain"])
				if e != nil {
					return e
				}
				var b strings.Builder
				for _, site := range result.Added {
					fmt.Fprintf(&b, "added %s folder=%s template=%s db=%s/%s php=%s port=%d\n", site.Domain, filepath.Base(site.Directory), site.Template, site.Database, site.DatabaseName, site.PHP, site.HTTPPort)
				}
				for _, v := range result.Skipped {
					fmt.Fprintf(&b, "skipped %s %s\n", v.Name, v.Code)
				}
				fmt.Fprintf(&b, "total added=%d skipped=%d\n", len(result.Added), len(result.Skipped))
				return write(b.String())
			}
			if id := a.values["https"]; id != "" {
				site, e := s.Find(id)
				if e != nil {
					return e
				}
				if len(a.positionals) != 1 || !settings.OneOf(a.positionals[0], "on", "off") {
					return errors.New("--https ID on|off")
				}
				return r.ConfigureHTTPS(ctx, site, a.positionals[0] == "on", a.value("source", "auto"), a.values["cert"], a.values["key"], a.flags["renew"])
			}
			if mode := a.values["lan-access"]; mode != "" {
				if !settings.OneOf(mode, "on", "off") {
					return errors.New("--lan-access on|off")
				}
				old := s.LANAccess
				s.LANAccess = mode == "on"
				if e := s.Save(); e != nil {
					return e
				}
				if r.Alive(s.WebServer) {
					if e := r.Reload(ctx); e != nil {
						s.LANAccess = old
						_ = s.Save()
						_ = r.Reload(ctx)
						return e
					}
				}
				return nil
			}
			if server := a.values["web-server"]; server != "" {
				if !settings.OneOf(server, "nginx", "apache") {
					return errors.New("--web-server nginx|apache")
				}
				old := s.WebServer
				running := r.Alive(old)
				s.WebServer = server
				if e := s.Save(); e != nil {
					return e
				}
				if running {
					if e := r.Reload(ctx); e != nil {
						s.WebServer = old
						_ = s.Save()
						_ = r.Reload(ctx)
						return e
					}
				}
				return nil
			}
			if key := a.value("config-check", a.values["config-save"]); key != "" {
				path, e := r.ConfigPath(key)
				if e != nil {
					return e
				}
				b, e := os.ReadFile(a.values["input"])
				if e != nil {
					return e
				}
				return r.SaveConfig(ctx, path, string(b), a.values["config-check"] != "")
			}
			if version := a.values["php-extensions"]; version != "" {
				on, off := split(a.values["enable"]), split(a.values["disable"])
				if id := a.values["site"]; id != "" {
					site, e := s.Find(id)
					if e != nil {
						return e
					}
					if site.PHP != version {
						return errors.New("site uses a different PHP version")
					}
					if a.flags["follow-version"] {
						on, off = nil, nil
					}
					return r.SetSiteExtensions(ctx, site, on, off)
				}
				path, e := r.ConfigPath("php" + version)
				if e != nil {
					return e
				}
				b, e := os.ReadFile(path)
				if e != nil {
					return e
				}
				text, e := engine.ApplyExtensions(string(b), on, off)
				if e != nil {
					return e
				}
				return r.SaveConfig(ctx, path, text, false)
			}
			if id := a.values["rewrite"]; id != "" {
				site, e := s.Find(id)
				if e != nil {
					return e
				}
				b, e := os.ReadFile(a.values["input"])
				if e != nil {
					return e
				}
				return r.SaveRewrite(ctx, site, string(b))
			}
			if id := a.values["check-update"]; id != "" {
				site, e := s.Find(id)
				if e != nil {
					return e
				}
				text, e := r.CheckSiteUpdate(ctx, site)
				if e == nil {
					fmt.Println(text)
				}
				return e
			}
			if id := a.values["reset-cms-admin"]; id != "" {
				site, e := s.Find(id)
				if e != nil {
					return e
				}
				return r.ResetCMSAdmin(ctx, site)
			}
			if id := a.values["install-cms"]; id != "" {
				site, e := s.Find(id)
				if e != nil {
					return e
				}
				return r.InstallCMS(ctx, site)
			}
			if id := a.values["install-app"]; id != "" {
				site, e := s.Find(id)
				if e != nil {
					return e
				}
				return r.InstallApplication(ctx, site, a.values["application"])
			}
			return errors.New("no action selected; use --help")
		})
	}
	close, first, err := platform.Instance(s.Root)
	if err != nil {
		return err
	}
	defer close()
	if !first {
		return nil
	}
	return desktop.Run(s, r)
}
func split(v string) []string {
	out := []string{}
	for _, name := range strings.Split(v, ",") {
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// runMigration handles the commands that must work before the installation
// is loadable as a normal Go panel root.
func runMigration(a arguments, root string) (bool, error) {
	ctx := context.Background()
	var out io.Writer = os.Stdout
	if path := a.values["log"]; path != "" {
		// Installers run this executable without a console.
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return true, err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return true, err
		}
		defer file.Close()
		fmt.Fprintf(file, "--- %s %s %s\n", time.Now().Format("2006-01-02 15:04:05"), version.Product, version.Number)
		out = tee{file, os.Stdout}
	}
	o := migrate.Options{Root: root, DataBackup: a.values["data-backup"], Backup: a.values["backup"], RestoreData: a.flags["restore-data"], NoAutoRollback: a.flags["no-auto-rollback"], NoLaunch: a.flags["no-launch"], Incoming: split(a.values["incoming"]), Out: out}
	switch {
	case a.flags["migrate-inventory"]:
		inventory, err := migrate.Inspect(root)
		if err != nil {
			return true, err
		}
		b, err := json.MarshalIndent(inventory, "", "  ")
		if err != nil {
			return true, err
		}
		fmt.Println(string(b))
		if out := a.values["out"]; out != "" {
			if err = settings.AtomicWrite(out, append(b, 10), 0600); err != nil {
				return true, err
			}
		}
		if len(inventory.Blockers) > 0 {
			return true, errors.New("migration is blocked; see blockers")
		}
		return true, nil
	case a.flags["migrate-legacy"]:
		phase := a.value("phase", "all")
		if !settings.OneOf(phase, "all", "prepare", "finish") {
			return true, errors.New("--phase all|prepare|finish")
		}
		if phase != "finish" {
			if _, err := migrate.Prepare(ctx, o); err != nil {
				fmt.Fprintln(out, "ERROR:", err)
				return true, errors.New("migration was not prepared")
			}
		}
		if phase != "prepare" {
			if _, err := migrate.Finish(ctx, o); err != nil {
				fmt.Fprintln(out, "ERROR:", err)
				return true, errors.New("migration was not completed")
			}
		}
		return true, nil
	case a.flags["migrate-rollback"]:
		if _, err := migrate.Rollback(ctx, o); err != nil {
			fmt.Fprintln(out, "ERROR:", err)
			return true, errors.New("rollback was not completed")
		}
		return true, nil
	case a.flags["shutdown"]:
		return true, migrate.Shutdown(ctx, root)
	}
	return false, nil
}

// tee writes the log file first. A GUI-subsystem process started by an
// installer has no console, so a failed console write must not lose the log.
type tee struct{ file, console io.Writer }

func (t tee) Write(b []byte) (int, error) {
	_, _ = t.console.Write(b)
	return t.file.Write(b)
}
