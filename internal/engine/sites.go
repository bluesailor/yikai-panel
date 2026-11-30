package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
)

type CreateOptions struct {
	Name, Title, PHP, Database, Template, Directory, DatabaseName, DatabaseUser, DatabasePassword string
	HTTPPort                                                                                      int
	Register                                                                                      bool
	NoInstall                                                                                     bool
}

const BlankPHPIndex = "<?php declare(strict_types=1); ?><!doctype html><meta charset=\"utf-8\"><title>Yikai Panel</title><h1>Yikai Panel</h1><p>PHP project is ready.</p>"

func (r *Runtime) Create(ctx context.Context, o CreateOptions) (*settings.Site, error) {
	s := r.Settings
	o.Name = strings.ToLower(strings.TrimSpace(o.Name))
	if !strings.Contains(o.Name, ".") {
		o.Name += ".localhost"
	}
	if !settings.ValidDomain(o.Name) {
		return nil, errors.New("use a name such as demo or demo.localhost")
	}
	if _, err := s.Find(o.Name); err == nil {
		return nil, errors.New("project already registered")
	}
	if o.PHP == "" {
		o.PHP = s.PHPDefault
	}
	if o.Database == "" {
		o.Database = "mysql80"
	}
	if o.PHP == settings.PHPDisabled {
		o.Database = "none"
	}
	if o.Template == "" {
		o.Template = "php"
	}
	if (!settings.ValidPHP(o.PHP) && o.PHP != settings.PHPDisabled) || !settings.OneOf(o.Database, "mysql57", "mysql80", "sqlite", "none") || !settings.OneOf(o.Template, "php", "yikaicms", "wordpress", "import") {
		return nil, errors.New("unsupported project options")
	}
	if !o.Register && !settings.OneOf(o.Template, "php", "import") {
		return nil, errors.New("create a blank project or import a folder first, then install YikaiCMS or WordPress from that project")
	}
	if o.Template == "yikaicms" && settings.OneOf(o.PHP, "8.0", settings.PHPDisabled) {
		return nil, errors.New("YikaiCMS requires PHP 8.2 or later")
	}
	if o.Template == "wordpress" && !settings.OneOf(o.Database, "mysql57", "mysql80") {
		return nil, errors.New("WordPress requires MySQL")
	}
	id := regexp.MustCompile(`[^a-z0-9]`).ReplaceAllString(o.Name, "_")
	for _, site := range s.Sites {
		if site.ID == id {
			b := make([]byte, 4)
			if _, err := rand.Read(b); err != nil {
				return nil, err
			}
			id += "_" + hex.EncodeToString(b)
			break
		}
	}
	if o.DatabaseName == "" {
		o.DatabaseName = settings.DatabaseName(id)
	}
	if settings.OneOf(o.Database, "mysql57", "mysql80") {
		if !settings.ValidDatabase(o.DatabaseName) {
			return nil, errors.New("invalid database name")
		}
		for _, site := range s.Sites {
			if site.Database == o.Database && (strings.EqualFold(site.DatabaseName, o.DatabaseName) || o.DatabaseUser != "" && site.DatabaseUser != nil && strings.EqualFold(*site.DatabaseUser, o.DatabaseUser)) {
				return nil, errors.New("database name or user already used by a project")
			}
		}
		if o.DatabaseUser != "" && (!regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`).MatchString(o.DatabaseUser) || strings.EqualFold(o.DatabaseUser, "root") || len(o.DatabasePassword) == 0 || len(o.DatabasePassword) > 64 || strings.ContainsAny(o.DatabasePassword, "\r\n\x00")) {
			return nil, errors.New("invalid project database credentials")
		}
	}
	dir := o.Directory
	if dir == "" {
		dir = r.Path("wwwroot", o.Name)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(dir, "\"\r\n\x00") {
		return nil, errors.New("invalid directory")
	}
	for _, site := range s.Sites {
		if strings.EqualFold(filepath.Clean(site.Directory), dir) {
			return nil, errors.New("folder already registered")
		}
	}
	existing := o.Template == "import" || o.Register
	if existing {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("select a folder")
		}
	} else if settings.Exists(dir) {
		return nil, errors.New("destination folder already exists")
	}
	port := 8081
	for _, site := range s.Sites {
		port = max(port, site.HTTPPort+1)
	}
	if o.HTTPPort != 0 {
		port = o.HTTPPort
		for _, p := range []int{s.DBManagerPort, s.DBFastCGIPort, s.MySQL57Port, s.MySQL80Port} {
			if p == port {
				return nil, errors.New("port belongs to panel or MySQL")
			}
		}
		for _, site := range s.Sites {
			if site.HTTPPort == port && port != s.SharedHTTPPort || site.HTTPS && site.HTTPSPort == port {
				return nil, errors.New("port belongs to another project")
			}
		}
		if err := checkPortFree(port); err != nil {
			return nil, err
		}
	}
	if port < 1 || port > 65535 {
		return nil, errors.New("HTTP port out of range")
	}
	if !existing {
		if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
			return nil, err
		}
		stage, err := os.MkdirTemp(filepath.Dir(dir), ".yikai-create-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(stage)
		index, body := "index.php", BlankPHPIndex
		if o.PHP == settings.PHPDisabled {
			index, body = "index.html", `<!doctype html><meta charset="utf-8"><title>Yikai Panel</title><h1>Yikai Panel</h1><p>Static website is ready.</p>`
		}
		if err = settings.AtomicWrite(filepath.Join(stage, index), []byte(body), 0600); err != nil {
			return nil, err
		}
		if err = os.MkdirAll(filepath.Join(stage, "storage"), 0700); err != nil {
			return nil, err
		}
		if err = os.Rename(stage, dir); err != nil {
			return nil, err
		}
	}
	site := &settings.Site{ID: id, Title: strings.TrimSpace(o.Title), Domain: o.Name, Directory: dir, Template: o.Template, PHP: o.PHP, Database: o.Database, DatabaseName: o.DatabaseName, HTTPPort: port, FastCGIPort: 9085 + len(s.Sites), PortPinned: o.HTTPPort != 0, CertificateSource: "auto"}
	if o.DatabaseUser != "" && settings.OneOf(o.Database, "mysql57", "mysql80") {
		site.DatabaseUser = &o.DatabaseUser
		site.DatabasePassword = &o.DatabasePassword
	}
	s.Sites = append(s.Sites, site)
	if err = s.Save(); err != nil {
		s.Sites = s.Sites[:len(s.Sites)-1]
		if !existing {
			r.Log("Project files preserved after config save failure: " + dir)
		}
		return nil, err
	}
	return site, nil
}
func checkPortFree(p int) error {
	if p < 1 || p > 65535 {
		return errors.New("port must be 1-65535")
	}
	if pid := platform.ListenerPID(p); pid > 0 {
		return fmt.Errorf("port %d in use by %s", p, platform.DescribePID(pid))
	}
	return nil
}
func CopyTree(source, target string) error {
	source, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(source, target)
	if err != nil {
		return err
	}
	if rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return errors.New("destination is inside source")
	}
	return filepath.WalkDir(source, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Name() == ".git" || d.Name() == ".svn" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
			return fmt.Errorf("linked files are not copied: %s", path)
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(target, relative)
		if d.IsDir() {
			return os.MkdirAll(dest, 0700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file: %s", path)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
}
func (r *Runtime) wordPressConfig(dir string, o CreateOptions) error {
	text, err := os.ReadFile(filepath.Join(dir, "wp-config-sample.php"))
	if err != nil {
		return err
	}
	user, password := r.Settings.MySQLUser, r.Settings.DatabasePassword(o.Database)
	if o.DatabaseUser != "" {
		user, password = o.DatabaseUser, o.DatabasePassword
	}
	value := string(text)
	for key, v := range map[string]string{"DB_NAME": o.DatabaseName, "DB_USER": user, "DB_PASSWORD": password, "DB_HOST": fmt.Sprintf("127.0.0.1:%d", r.Settings.DatabasePort(o.Database))} {
		pattern := regexp.MustCompile(`(?m)define\(\s*'` + key + `'\s*,[^;]+;`)
		value = pattern.ReplaceAllStringFunc(value, func(string) string { return "define('" + key + "', " + phpText(v) + ");" })
	}
	for strings.Contains(value, "put your unique phrase here") {
		b := make([]byte, 32)
		if _, err = rand.Read(b); err != nil {
			return err
		}
		value = strings.Replace(value, "put your unique phrase here", hex.EncodeToString(b), 1)
	}
	return settings.AtomicWrite(filepath.Join(dir, "wp-config.php"), []byte(value), 0600)
}
func phpText(v string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(v) + "'"
}
func (r *Runtime) InstallCMS(ctx context.Context, s *settings.Site) error {
	if s.Template != "yikaicms" {
		return errors.New("not a CMS project")
	}
	if !s.UsesPHP() {
		return errors.New("enable PHP in project settings before installing YikaiCMS")
	}
	if settings.Exists(filepath.Join(s.Directory, "installed.lock")) {
		return nil
	}
	if err := r.StartSite(ctx, s); err != nil {
		return err
	}
	dbuser, dbpass := r.Settings.MySQLUser, r.Settings.DatabasePassword(s.Database)
	if s.DatabaseUser != nil {
		dbuser = *s.DatabaseUser
		if s.DatabasePassword != nil {
			dbpass = *s.DatabasePassword
		}
	}
	driver := "mysql"
	if s.Database == "sqlite" {
		driver = "sqlite"
		dbuser = ""
		dbpass = ""
	}
	title := s.Title
	if title == "" {
		title = s.Domain
	}
	values := url.Values{"action": {"install"}, "db_driver": {driver}, "db_host": {"127.0.0.1"}, "db_port": {fmt.Sprint(r.Settings.DatabasePort(s.Database))}, "db_name": {s.DatabaseName}, "db_user": {dbuser}, "db_pass": {dbpass}, "db_prefix": {"yikai_"}, "db_create": {"1"}, "admin_user": {r.Settings.CMSAdminUser}, "admin_pass": {r.Settings.CMSAdminPassword}, "admin_email": {""}, "admin_lang": {r.Settings.Language}, "site_name": {title}, "site_url": {r.SiteURL(s)}, "site_lang": {r.Settings.Language}, "install_demo": {"0"}}
	req, err := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("http://127.0.0.1:%d/install/index.php", s.HTTPPort), strings.NewReader(values.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Host = s.Domain
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("installer HTTP %d", resp.StatusCode)
	}
	var result struct {
		Success bool
		Message string
	}
	if json.Unmarshal(body, &result) != nil || !result.Success {
		return errors.New("CMS installer did not report success")
	}
	if !settings.Exists(filepath.Join(s.Directory, "installed.lock")) || !settings.Exists(filepath.Join(s.Directory, "config", "config.php")) {
		return errors.New("installer returned success but installation files are missing")
	}
	r.Log("CMS installed: " + s.Domain)
	return nil
}

type ScanSkip struct{ Name, Code string }
type ScanResult struct {
	Added   []*settings.Site
	Skipped []ScanSkip
}

func (r *Runtime) Scan(ctx context.Context, folder, php string, includePlain bool) (ScanResult, error) {
	out := ScanResult{Added: []*settings.Site{}, Skipped: []ScanSkip{}}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return out, err
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := strings.Contains(entries[i].Name(), "."), strings.Contains(entries[j].Name(), ".")
		if a != b {
			return a
		}
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		skip := func(code string) { out.Skipped = append(out.Skipped, ScanSkip{name, code}) }
		if strings.HasPrefix(name, ".") {
			skip("hidden")
			continue
		}
		domain := strings.ToLower(name)
		if !strings.Contains(domain, ".") {
			if !includePlain {
				skip("plain-name")
				continue
			}
			if !regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9_-]{0,60}[a-zA-Z0-9])?$`).MatchString(name) {
				skip("plain-name-invalid")
				continue
			}
			domain = strings.ReplaceAll(domain, "_", "-") + ".localhost"
			if settings.Exists(filepath.Join(folder, domain)) {
				skip("name-conflict")
				continue
			}
		}
		if !settings.ValidDomain(domain) {
			skip("not-a-domain")
			continue
		}
		if _, err := r.Settings.Find(domain); err == nil {
			skip("domain-taken")
			continue
		}
		dir, _ := filepath.Abs(filepath.Join(folder, name))
		registered := false
		for _, s := range r.Settings.Sites {
			if strings.EqualFold(s.Directory, dir) {
				registered = true
			}
		}
		if registered {
			skip("folder-registered")
			continue
		}
		template, database := "php", "mysql80"
		if settings.Exists(filepath.Join(dir, "config", "version.php")) {
			template = "yikaicms"
		}
		if settings.Exists(filepath.Join(dir, "wp-includes", "version.php")) {
			template = "wordpress"
		}
		if settings.Exists(filepath.Join(dir, "storage", "database.sqlite")) {
			database = "sqlite"
		}
		version := php
		if template == "yikaicms" && version == "8.0" {
			version = r.InternalPHP()
		}
		dbName := ""
		for _, p := range []string{filepath.Join("config", "config.php"), "wp-config.php", ".env"} {
			b, e := os.ReadFile(filepath.Join(dir, p))
			if e == nil {
				m := regexp.MustCompile(`DB_NAME['"\s]*[=,]\s*['"]([A-Za-z0-9_]{1,64})['"]`).FindStringSubmatch(string(b))
				if m != nil {
					dbName = m[1]
					break
				}
			}
		}
		site, e := r.Create(ctx, CreateOptions{Name: domain, Title: strings.Split(domain, ".")[0], PHP: version, Database: database, DatabaseName: dbName, Template: template, Directory: dir, Register: true, NoInstall: true})
		if e != nil {
			skip("register-failed")
			r.Log("Scan skipped " + name + ": " + e.Error())
			continue
		}
		out.Added = append(out.Added, site)
	}
	return out, nil
}
