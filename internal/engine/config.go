package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func (r *Runtime) ConfigPath(key string) (string, error) {
	switch key {
	case "nginx", "apache":
		return r.Path("config", "custom-"+key+".conf"), nil
	case "mysql57", "mysql80":
		return r.Path("config", "custom-"+key+".ini"), nil
	case "php8.0", "php8.2", "php8.3", "php8.4", "php8.5", "php8.6":
		return r.Path("soft", "php", strings.TrimPrefix(key, "php"), "php.ini"), nil
	}
	return "", errors.New("unknown configuration key")
}
func (r *Runtime) SaveConfig(ctx context.Context, path, text string, checkOnly bool) (resultErr error) {
	if len(text) > 1<<20 {
		return errors.New("configuration exceeds 1 MB")
	}
	key := ""
	for _, k := range []string{"nginx", "apache", "mysql80", "mysql57", "php8.0", "php8.2", "php8.3", "php8.4", "php8.5", "php8.6"} {
		p, _ := r.ConfigPath(k)
		if strings.EqualFold(filepath.Clean(p), filepath.Clean(path)) {
			key = k
			break
		}
	}
	if key == "" {
		return errors.New("configuration path is not managed by this panel")
	}
	old, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	restore := func() {
		if exists {
			_ = settings.AtomicWrite(path, old, 0600)
		} else {
			_ = os.Remove(path)
		}
	}
	if !checkOnly {
		if err = settings.Backup(path, r.Settings.Root); err != nil {
			return err
		}
	}
	if err = settings.AtomicWrite(path, []byte(text), 0600); err != nil {
		return err
	}
	committed := false
	restartKey := ""
	defer func() {
		if !committed {
			restore()
			if restartKey != "" {
				resultErr = errors.Join(resultErr, r.Service(context.Background(), restartKey, "restart"))
			}
		}
	}()
	if strings.HasPrefix(key, "php") {
		version := strings.TrimPrefix(key, "php")
		output, e := Run(ctx, r.Path("soft", "php", version, "php.exe"), "", "-c", path, "-d", "display_errors=stderr", "-r", "echo 'panel-php-ok';")
		if e != nil {
			return e
		}
		if !strings.Contains(output, "panel-php-ok") || strings.Contains(strings.ToLower(output), "unable to load") {
			return errors.New("PHP configuration did not load cleanly")
		}
		if !checkOnly {
			running := false
			for _, p := range r.Processes() {
				if strings.HasPrefix(p.Key, "php-pool-"+version) {
					running = true
				}
			}
			if running {
				restartKey = key
				if e = r.Service(ctx, key, "restart"); e != nil {
					return e
				}
			}
		}
	} else if key == "nginx" || key == "apache" {
		if key != r.Settings.WebServer {
			return errors.New("select this web server before validating its configuration")
		}
		generated, e := r.NginxConfig()
		if key == "apache" {
			generated, e = r.ApacheConfig()
		}
		if e != nil {
			return e
		}
		exe, args, config := r.webCommand()
		prior, _ := os.ReadFile(config)
		if e = settings.AtomicWrite(config, []byte(generated), 0600); e != nil {
			return e
		}
		defer func() {
			if committed {
				return
			}
			if prior != nil {
				_ = settings.AtomicWrite(config, prior, 0600)
			} else {
				_ = os.Remove(config)
			}
		}()
		if _, e = Run(ctx, exe, "", append(args, "-t")...); e != nil {
			return e
		}
		if !checkOnly && r.Alive(key) {
			restartKey = "web"
			if e = r.Reload(ctx); e != nil {
				return e
			}
		}
	} else {
		// mysqld --verbose --help validates option names without starting or touching data.
		temp := r.Path("temp", "go-check-"+key+".ini")
		if err = settings.AtomicWrite(temp, []byte("[mysqld]\n"+text), 0600); err != nil {
			return err
		}
		defer os.Remove(temp)
		if _, err = Run(ctx, r.Path("soft", "mysql", settings.DatabaseVersion(key), "bin", "mysqld.exe"), "", "--defaults-file="+temp, "--verbose", "--help"); err != nil {
			return err
		}
		if !checkOnly && r.Alive(key) {
			restartKey = key
			if err = r.Service(ctx, key, "restart"); err != nil {
				return err
			}
		}
	}
	if checkOnly {
		return nil
	}
	committed = true
	return nil
}
func (r *Runtime) SaveRewrite(ctx context.Context, s *settings.Site, text string) error {
	if r.Settings.WebServer != "nginx" {
		return errors.New("custom Nginx rules require Nginx")
	}
	if len(text) > 131072 {
		return errors.New("rewrite rules exceed 128 KB")
	}
	old := s.RewriteRules
	enabled := s.Enabled
	if strings.TrimSpace(text) == "" {
		s.RewriteRules = nil
	} else {
		s.RewriteRules = &text
	}
	s.Enabled = true
	content, err := r.NginxConfig()
	s.Enabled = enabled
	if err != nil {
		s.RewriteRules = old
		return err
	}
	if err = r.ensureWebFiles(); err != nil {
		s.RewriteRules = old
		return err
	}
	check := r.Path("temp", "go-rewrite-check.conf")
	if err = settings.AtomicWrite(check, []byte(content), 0600); err != nil {
		s.RewriteRules = old
		return err
	}
	defer os.Remove(check)
	if _, err = Run(ctx, r.Path("soft", "nginx", "nginx.exe"), "", "-p", slash(r.Path("soft", "nginx"))+"/", "-c", slash(check), "-t"); err != nil {
		s.RewriteRules = old
		return err
	}
	if err = r.Settings.Save(); err != nil {
		s.RewriteRules = old
		return err
	}
	if r.Alive("nginx") {
		if err = r.Reload(ctx); err != nil {
			s.RewriteRules = old
			_ = r.Settings.Save()
			_ = r.Reload(ctx)
			return err
		}
	}
	return nil
}
func (r *Runtime) SetSiteExtensions(ctx context.Context, s *settings.Site, on, off []string) error {
	ini, err := os.ReadFile(r.Path("soft", "php", s.PHP, "php.ini"))
	if err != nil {
		return err
	}
	if _, err = ApplyExtensions(string(ini), on, off); err != nil {
		return err
	}
	for _, name := range on {
		if !settings.Exists(r.Path("soft", "php", s.PHP, "ext", "php_"+name+".dll")) {
			return fmt.Errorf("extension DLL missing: %s", name)
		}
	}
	oldOn, oldOff := s.ExtensionsOn, s.ExtensionsOff
	s.ExtensionsOn = on
	s.ExtensionsOff = off
	if err = r.Settings.Save(); err != nil {
		s.ExtensionsOn, s.ExtensionsOff = oldOn, oldOff
		return err
	}
	if s.Enabled && r.Alive(r.Settings.WebServer) {
		if err = r.Start(ctx); err != nil {
			s.ExtensionsOn, s.ExtensionsOff = oldOn, oldOff
			_ = r.Settings.Save()
			_ = r.Start(ctx)
			return err
		}
	}
	return nil
}
func (r *Runtime) EditSite(ctx context.Context, s *settings.Site, title, php, admin string, port int) error {
	if (!settings.ValidPHP(php) && php != settings.PHPDisabled) || s.Template == "yikaicms" && php == "8.0" {
		return errors.New("unsupported PHP version")
	}
	if strings.ContainsAny(admin, "\r\n?#") || strings.Contains(admin, "://") {
		return errors.New("admin path must be a relative URL path")
	}
	if port != s.HTTPPort {
		if err := checkPortFree(port); err != nil {
			return err
		}
		for _, p := range []int{r.Settings.DBManagerPort, r.Settings.DBFastCGIPort, r.Settings.MySQL57Port, r.Settings.MySQL80Port} {
			if p == port {
				return errors.New("port belongs to panel")
			}
		}
		for _, v := range r.Settings.Sites {
			if v.ID != s.ID && (v.HTTPPort == port && port != r.Settings.SharedHTTPPort || v.HTTPS && v.HTTPSPort == port) {
				return errors.New("port belongs to another project")
			}
		}
	}
	old := *s
	s.Title = title
	s.PHP = php
	s.AdminPath = admin
	s.HTTPPort = port
	s.PortPinned = true
	if err := r.Settings.Save(); err != nil {
		*s = old
		return err
	}
	if s.Enabled && r.Alive(r.Settings.WebServer) {
		if err := r.Start(ctx); err != nil {
			*s = old
			_ = r.Settings.Save()
			_ = r.Start(ctx)
			return err
		}
	}
	return nil
}
func (r *Runtime) ResetCMSAdmin(ctx context.Context, s *settings.Site) error {
	if s.Template != "yikaicms" {
		return errors.New("not a CMS project")
	}
	if err := r.EnsureTools(); err != nil {
		return err
	}
	if settings.OneOf(s.Database, "mysql57", "mysql80") {
		if err := r.startDatabase(ctx, s.Database); err != nil {
			return err
		}
	}
	b, err := json.Marshal(map[string]string{"dir": s.Directory, "user": r.Settings.CMSAdminUser, "password": r.Settings.CMSAdminPassword})
	if err != nil {
		return err
	}
	out, err := Run(ctx, r.Path("soft", "php", r.InternalPHP(), "php.exe"), string(b), "-c", r.Path("soft", "php", r.InternalPHP(), "php.ini"), r.Path("soft", "db-manager", "cms-admin-reset.php"))
	if err != nil {
		return err
	}
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(out), &result) != nil || !result.OK {
		return fmt.Errorf("CMS admin reset failed: %s", result.Error)
	}
	r.Log("CMS administrator reset: " + s.Domain)
	return nil
}
