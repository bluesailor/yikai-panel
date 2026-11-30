package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
	resources "github.com/bluesailor/yikai-panel/src"
)

func (r *Runtime) InternalPHP() string {
	for _, v := range []string{"8.4", "8.5", "8.6", "8.3", "8.2", r.Settings.PHPDefault, "8.0"} {
		if settings.Exists(r.Path("soft", "php", v, "php-cgi.exe")) {
			return v
		}
	}
	return r.Settings.PHPDefault
}
func (r *Runtime) InstalledPHPVersions() []string {
	out := []string{}
	for _, v := range settings.KnownPHPVersions {
		if settings.Exists(r.Path("soft", "php", v, "php-cgi.exe")) {
			out = append(out, v)
		}
	}
	return out
}
func PoolID(s *settings.Site) string {
	changes := []string{}
	for _, e := range s.ExtensionsOn {
		changes = append(changes, "+"+strings.ToLower(e))
	}
	for _, e := range s.ExtensionsOff {
		changes = append(changes, "-"+strings.ToLower(e))
	}
	if len(changes) == 0 {
		return s.PHP
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i][1:] < changes[j][1:] })
	h := sha256.Sum256([]byte(strings.Join(changes, ",")))
	return fmt.Sprintf("%s-%x", s.PHP, h[:4])
}
func upstream(s *settings.Site) string {
	return "yikai_php_" + regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(PoolID(s), "_")
}
func (r *Runtime) pools() map[string][]*settings.Site {
	out := map[string][]*settings.Site{}
	for _, s := range r.Settings.Sites {
		if s.Enabled && s.UsesPHP() {
			key := PoolID(s)
			out[key] = append(out[key], s)
		}
	}
	return out
}
func freePort(desired int, used map[int]bool) (int, error) {
	for p := max(1, desired); p < min(65536, desired+500); p++ {
		if !used[p] && platform.ListenerPID(p) == 0 {
			used[p] = true
			return p, nil
		}
	}
	return 0, fmt.Errorf("no free port near %d", desired)
}
func (r *Runtime) preparePorts() error {
	s := r.Settings
	used := map[int]bool{}
	web := r.Alive(s.WebServer)
	alloc := func(p *int, keep bool) error {
		if keep {
			used[*p] = true
			return nil
		}
		v, e := freePort(*p, used)
		if e == nil {
			*p = v
		}
		return e
	}
	for _, k := range []string{"mysql57", "mysql80"} {
		p := s.DatabasePort(k)
		pinned := s.MySQL80PortPinned
		if k == "mysql57" {
			pinned = s.MySQL57PortPinned
		}
		if !pinned && !r.Alive(k) && !settings.Exists(r.Path("data", k, "mysql")) && platform.ListenerPID(p) != 0 {
			var err error
			p, err = freePort(p, used)
			if err != nil {
				return err
			}
			if k == "mysql57" {
				s.MySQL57Port = p
			} else {
				s.MySQL80Port = p
			}
		}
		used[p] = true
	}
	if e := alloc(&s.DBManagerPort, web); e != nil {
		return e
	}
	if e := alloc(&s.DBFastCGIPort, r.Alive("php-db")); e != nil {
		return e
	}
	r.sharedPort = 0
	if s.SharedHTTPPort > 0 {
		used[s.SharedHTTPPort] = true
		pid := platform.ListenerPID(s.SharedHTTPPort)
		if pid == 0 || r.owns(s.WebServer, pid) {
			r.sharedPort = s.SharedHTTPPort
		}
	}
	// While the web server runs, the ports it already serves are kept. A
	// port held by another program is not one of those: a project that was
	// just created or enabled must move off it, or the web server cannot
	// bind when it restarts and every project goes down with it.
	ours := func(p int) bool {
		pid := platform.ListenerPID(p)
		return pid == 0 || r.owns("nginx", pid) || r.owns("apache", pid)
	}
	for _, site := range s.Sites {
		if err := alloc(&site.HTTPPort, site.PortPinned || (web && ours(site.HTTPPort))); err != nil {
			return err
		}
		if site.HTTPS {
			if site.HTTPSPort == 0 {
				site.HTTPSPort = 8443
			}
			if err := alloc(&site.HTTPSPort, site.PortPinned || (web && ours(site.HTTPSPort))); err != nil {
				return err
			}
		}
	}
	for id, sites := range r.pools() {
		ports := s.PHPPools[id]
		count := min(s.PHPPoolSize, len(sites))
		next := []int{}
		for i := 0; i < count; i++ {
			key := fmt.Sprintf("php-pool-%s#%d", id, i)
			p := 9100
			if i < len(ports) {
				p = ports[i]
			}
			if err := alloc(&p, r.Alive(key)); err != nil {
				return err
			}
			next = append(next, p)
		}
		s.PHPPools[id] = next
	}
	return s.Save()
}

func (r *Runtime) EnsureTools() error {
	// First validate every existing file; never overwrite a user's modified PHP tool.
	names := []string{"common.php", "index.php", "install-prefill.php", "adminer.php", "go-root-config-sync.php", "cms-admin-reset.php", "db-config-parser.php"}
	var known map[string]json.RawMessage
	b, _ := resources.Files.ReadFile("Assets/DatabaseTools/previous-hashes.json")
	_ = json.Unmarshal(b, &known)
	pending := map[string][]byte{}
	for _, name := range append(names, "bootstrap.php", "lang.php", "action.php", "style.css") {
		src := "Assets/DatabaseTools/" + name
		if name == "go-root-config-sync.php" {
			src = "Assets/DatabaseTools/root-config-sync.php"
		}
		if settings.OneOf(name, "bootstrap.php", "lang.php", "action.php", "style.css") {
			src = "db-manager/" + name
		}
		if name == "db-config-parser.php" {
			src = "go-assets/" + name
		}
		body, err := resources.Files.ReadFile(src)
		if err != nil {
			return err
		}
		if name == "go-root-config-sync.php" {
			legacyBody := body
			body = []byte(strings.ReplaceAll(string(body), "'/phpstudy-transfer.php'", "'/db-config-parser.php'"))
			// Early Go previews used the legacy filename. Restore only our exact
			// generated variant, keeping a backup, so C# rollback recognizes its
			// own resource. User modifications are never replaced.
			legacyPath := r.Path("soft", "db-manager", "root-config-sync.php")
			if previous, e := os.ReadFile(legacyPath); e == nil && sha256.Sum256(previous) == sha256.Sum256(body) {
				if err := settings.Backup(legacyPath, r.Settings.Root); err != nil {
					return err
				}
				pending[legacyPath] = legacyBody
			}
		}
		target := r.Path("soft", "db-manager", name)
		old, e := os.ReadFile(target)
		if e == nil {
			if sha256.Sum256(old) == sha256.Sum256(body) {
				continue
			}
			h := fmt.Sprintf("%X", sha256.Sum256(old))
			var hashes []string
			var single string
			if json.Unmarshal(known[name], &hashes) != nil {
				_ = json.Unmarshal(known[name], &single)
				hashes = []string{single}
			}
			ok := false
			for _, v := range hashes {
				if v == h {
					ok = true
				}
			}
			if !ok {
				return fmt.Errorf("database tool was modified: %s; preserved", target)
			}
			if err = settings.Backup(target, r.Settings.Root); err != nil {
				return err
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		pending[target] = body
	}
	for path, b := range pending {
		if e := settings.AtomicWrite(path, b, 0600); e != nil {
			return e
		}
	}
	return os.MkdirAll(r.Path("temp", "sessions-phpmyadmin"), 0700)
}
func projectDatabases(sites []*settings.Site) map[string]bool {
	needed := map[string]bool{}
	for _, site := range sites {
		if site.Enabled && site.UsesPHP() && settings.OneOf(site.Database, "mysql57", "mysql80") {
			needed[site.Database] = true
		}
	}
	return needed
}

func (r *Runtime) Start(ctx context.Context) error {
	return r.startProjectEnvironment(ctx, true, true)
}

func (r *Runtime) startProjectEnvironment(ctx context.Context, startPHP, startMySQL bool) error {
	if err := r.EnsureTools(); err != nil {
		return err
	}
	if err := r.preparePorts(); err != nil {
		return err
	}
	if startMySQL {
		needed := projectDatabases(r.Settings.Sites)
		for _, kind := range []string{"mysql80", "mysql57"} {
			if needed[kind] {
				if err := r.startDatabase(ctx, kind); err != nil {
					return err
				}
			}
		}
	}
	prepareDatabase := map[string]bool{"none": true, "sqlite": startPHP, "mysql80": startMySQL, "mysql57": startMySQL}
	for _, s := range r.Settings.Sites {
		if s.Enabled && s.UsesPHP() && prepareDatabase[s.Database] {
			if err := r.prepareDatabase(ctx, s); err != nil {
				return err
			}
		}
	}
	if startPHP && len(r.pools()) > 0 {
		r.Log("Starting project PHP")
		if err := r.startPools(ctx, ""); err != nil {
			return err
		}
		if err := r.startDBPage(ctx); err != nil {
			return err
		}
	}
	r.Log("Starting or reloading " + r.Settings.WebServer)
	if err := r.Reload(ctx); err != nil {
		return err
	}
	if err := r.stopUnused(ctx); err != nil {
		return err
	}
	r.Log("Ready")
	return nil
}
func (r *Runtime) StartSite(ctx context.Context, s *settings.Site) error {
	s.Enabled = true
	if err := r.Settings.Save(); err != nil {
		return err
	}
	if !s.UsesPHP() {
		return r.startProjectEnvironment(ctx, false, false)
	}
	return r.Start(ctx)
}
func (r *Runtime) StopSite(ctx context.Context, s *settings.Site) error {
	s.Enabled = false
	if err := r.Settings.Save(); err != nil {
		return err
	}
	if r.Alive(r.Settings.WebServer) {
		if err := r.Reload(ctx); err != nil {
			return err
		}
	}
	return r.stopUnused(ctx)
}
func (r *Runtime) stopUnused(ctx context.Context) error {
	needed := r.pools()
	for _, p := range r.Processes() {
		if strings.HasPrefix(p.Key, "php-pool-") {
			id := strings.TrimPrefix(strings.Split(p.Key, "#")[0], "php-pool-")
			if _, ok := needed[id]; !ok {
				if err := r.stopProcess(ctx, p.Key); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
func (r *Runtime) Stop(ctx context.Context) error {
	for _, key := range []string{"nginx", "apache"} {
		if err := r.stopProcess(ctx, key); err != nil {
			return err
		}
	}
	for _, p := range r.Processes() {
		if strings.HasPrefix(p.Key, "php-") {
			if err := r.stopProcess(ctx, p.Key); err != nil {
				return err
			}
		}
	}
	for _, key := range []string{"mysql80", "mysql57"} {
		if err := r.stopProcess(ctx, key); err != nil {
			return err
		}
	}
	r.Log("Stopped")
	return r.saveProcesses()
}
func (r *Runtime) Service(ctx context.Context, key, action string) error {
	if !settings.OneOf(action, "start", "stop", "restart") {
		return errors.New("invalid service action")
	}
	if key == TransferService {
		if action == "stop" {
			return r.StopTransfer(ctx)
		}
		if action == "start" && r.Alive(TransferService) {
			return nil
		}
		options, err := r.TransferOptions()
		if err != nil {
			return err
		}
		if action == "restart" {
			if err := r.StopTransfer(ctx); err != nil {
				return err
			}
		}
		return r.StartTransfer(ctx, options)
	}
	if !settings.OneOf(key, "web", "php", "mysql80", "mysql57", "dbpage") && !(strings.HasPrefix(key, "php") && settings.ValidPHP(strings.TrimPrefix(key, "php"))) {
		return errors.New("invalid service")
	}
	if key == "web" {
		key = r.Settings.WebServer
	}
	if key == "dbpage" {
		key = "php-db"
	}
	if action != "start" {
		if strings.HasPrefix(key, "php") && key != "php-db" {
			for _, p := range r.Processes() {
				if strings.HasPrefix(p.Key, "php-pool-") && (key == "php" || strings.HasPrefix(p.Key, "php-pool-"+strings.TrimPrefix(key, "php"))) {
					if err := r.stopProcess(ctx, p.Key); err != nil {
						return err
					}
				}
			}
		} else if err := r.stopProcess(ctx, key); err != nil {
			return err
		}
	}
	if action == "stop" {
		return nil
	}
	if err := r.EnsureTools(); err != nil {
		return err
	}
	if err := r.preparePorts(); err != nil {
		return err
	}
	switch {
	case key == "nginx" || key == "apache":
		return r.Reload(ctx)
	case key == "php-db":
		return r.startDBPage(ctx)
	case key == "mysql80" || key == "mysql57":
		return r.startDatabase(ctx, key)
	default:
		return r.startPools(ctx, strings.TrimPrefix(key, "php"))
	}
}
func (r *Runtime) startPools(ctx context.Context, version string) error {
	for id, sites := range r.pools() {
		s := sites[0]
		if version != "" && s.PHP != version {
			continue
		}
		b, err := os.ReadFile(r.Path("soft", "php", s.PHP, "php.ini"))
		if err != nil {
			return err
		}
		text, err := ApplyExtensions(string(b), s.ExtensionsOn, s.ExtensionsOff)
		if err != nil {
			return err
		}
		text += "\nauto_prepend_file=\"" + slash(r.Path("soft", "db-manager", "install-prefill.php")) + "\"\n"
		ini := r.Path("config", "panel-php-pool-"+id+".ini")
		if err = settings.AtomicWrite(ini, []byte(text), 0600); err != nil {
			return err
		}
		needsStart := false
		for i := range r.Settings.PHPPools[id] {
			if !r.Alive(fmt.Sprintf("php-pool-%s#%d", id, i)) {
				needsStart = true
			}
		}
		if needsStart {
			probe, e := Run(ctx, r.Path("soft", "php", s.PHP, "php.exe"), "", "-c", ini, "-d", "opcache.enable=0", "-d", "display_errors=stderr", "-r", "echo 'panel-php-ready';")
			if e != nil {
				return e
			}
			lower := strings.ToLower(probe)
			if !strings.Contains(probe, "panel-php-ready") || strings.Contains(lower, "unable to load") || strings.Contains(lower, "php startup:") {
				return fmt.Errorf("PHP %s configuration did not load cleanly; check extension paths and %s", s.PHP, ini)
			}
		}
		for i, p := range r.Settings.PHPPools[id] {
			key := fmt.Sprintf("php-pool-%s#%d", id, i)
			if err = r.start(key, r.Path("soft", "php", s.PHP, "php-cgi.exe"), "-c", ini, "-d", "opcache.enable=0", "-b", fmt.Sprintf("127.0.0.1:%d", p)); err != nil {
				return err
			}
			if err = r.waitPort(ctx, key, p); err != nil {
				return err
			}
		}
	}
	return nil
}
func ApplyExtensions(text string, on, off []string) (string, error) {
	changes := map[string]bool{}
	valid := regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
	for _, list := range []struct {
		names   []string
		enabled bool
	}{{on, true}, {off, false}} {
		for _, name := range list.names {
			name = strings.ToLower(strings.TrimSpace(name))
			if !valid.MatchString(name) {
				return "", fmt.Errorf("invalid extension %q", name)
			}
			if !list.enabled && settings.OneOf(name, "pdo_mysql", "mysqli", "sqlite3", "pdo_sqlite", "mbstring", "openssl") {
				return "", fmt.Errorf("required extension: %s", name)
			}
			changes[name] = list.enabled
		}
	}
	pattern := regexp.MustCompile(`(?i)^\s*;?\s*(zend_extension|extension)\s*=\s*"?(?:php_)?([a-z0-9_]+)(?:\.dll)?"?\s*(?:;.*)?$`)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	seen := map[string]bool{}
	for i, line := range lines {
		m := pattern.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := strings.ToLower(m[2])
		enable, ok := changes[name]
		if !ok {
			continue
		}
		prefix := ";"
		if enable {
			prefix = ""
		}
		lines[i] = prefix + m[1] + "=" + name
		seen[name] = true
	}
	for name, on := range changes {
		if on && !seen[name] {
			kind := "extension"
			if settings.OneOf(name, "xdebug", "opcache") {
				kind = "zend_extension"
			}
			lines = append(lines, kind+"="+name)
		}
	}
	return strings.Join(lines, "\n"), nil
}
func (r *Runtime) startDBPage(ctx context.Context) error {
	v := r.InternalPHP()
	ini := r.Path("config", "phpmyadmin-php.ini")
	{
		b, err := os.ReadFile(r.Path("soft", "php", v, "php.ini"))
		if err != nil {
			return err
		}
		b = append(b, []byte("\nsession.save_path=\""+slash(r.Path("temp", "sessions-phpmyadmin"))+"\"\n")...)
		if err = settings.AtomicWrite(ini, b, 0600); err != nil {
			return err
		}
	}
	if err := r.start("php-db", r.Path("soft", "php", v, "php-cgi.exe"), "-c", ini, "-d", "opcache.enable=0", "-d", "extension_dir="+slash(r.Path("soft", "php", v, "ext")), "-b", fmt.Sprintf("127.0.0.1:%d", r.Settings.DBFastCGIPort)); err != nil {
		return err
	}
	return r.waitPort(ctx, "php-db", r.Settings.DBFastCGIPort)
}
func (r *Runtime) startDatabase(ctx context.Context, kind string) error {
	if r.Alive(kind) {
		return nil
	}
	for _, dir := range []string{"logs", "temp", "config"} {
		if err := os.MkdirAll(r.Path(dir), 0700); err != nil {
			return err
		}
	}
	s := r.Settings
	version := settings.DatabaseVersion(kind)
	base := r.Path("soft", "mysql", version)
	exe := filepath.Join(base, "bin", "mysqld.exe")
	if !settings.Exists(exe) {
		return fmt.Errorf("MySQL %s is not installed", version)
	}
	r.Log("Starting MySQL " + version)
	data := r.Path("data", kind)
	if err := os.MkdirAll(data, 0700); err != nil {
		return err
	}
	ini := r.Path("config", "panel-"+kind+".ini")
	body := fmt.Sprintf("[mysqld]\nbasedir=\"%s\"\ndatadir=\"%s\"\nport=%d\nbind-address=127.0.0.1\ncharacter-set-server=utf8mb4\ncollation-server=utf8mb4_general_ci\nmax_allowed_packet=128M\nlog-error=\"%s\"\n", slash(base), slash(data), s.DatabasePort(kind), slash(r.Path("logs", "panel-"+kind+".log")))
	if kind == "mysql80" {
		body += "mysqlx=0\n"
	}
	if b, e := os.ReadFile(r.Path("config", "custom-"+kind+".ini")); e == nil {
		body += "\n" + string(b)
	}
	if err := settings.AtomicWrite(ini, []byte(body), 0600); err != nil {
		return err
	}
	pending := filepath.Join(data, ".yikai-initializing")
	if !settings.Exists(filepath.Join(data, "mysql")) {
		entries, err := os.ReadDir(data)
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			return fmt.Errorf("incomplete database directory: %s; preserve it and inspect logs", data)
		}
		r.Log("Initializing MySQL " + version + " data directory")
		if _, err = Run(ctx, exe, "", "--defaults-file="+ini, "--initialize-insecure"); err != nil {
			return err
		}
		if err = settings.AtomicWrite(pending, []byte("Initialize password on first start"), 0600); err != nil {
			return err
		}
	}
	args := []string{"--defaults-file=" + ini}
	initial := r.Path("temp", kind+"-initial.sql")
	if settings.Exists(pending) {
		if err := settings.AtomicWrite(initial, []byte("ALTER USER 'root'@'localhost' IDENTIFIED BY "+sqlText(s.DatabasePassword(kind))+";\n"), 0600); err != nil {
			return err
		}
		args = append(args, "--init-file="+initial)
	}
	if err := r.start(kind, exe, args...); err != nil {
		return err
	}
	if err := r.waitPort(ctx, kind, s.DatabasePort(kind)); err != nil {
		return err
	}
	if _, err := r.query(ctx, kind, "SELECT 1;", s.MySQLUser, s.DatabasePassword(kind)); err != nil {
		return err
	}
	_ = os.Remove(initial)
	if settings.Exists(pending) {
		return os.Remove(pending)
	}
	return nil
}
func sqlText(v string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`, "\x00", `\0`, "\n", `\n`, "\r", `\r`).Replace(v) + "'"
}
func (r *Runtime) clientFile(kind, user, password string) (string, error) {
	if err := os.MkdirAll(r.Path("temp"), 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(r.Path("temp"), "go-client-*.ini")
	if err != nil {
		return "", err
	}
	name := f.Name()
	_ = f.Close()
	b := fmt.Sprintf("[client]\nhost=127.0.0.1\nport=%d\nuser=%s\npassword=%s\ndefault-character-set=utf8mb4\n", r.Settings.DatabasePort(kind), strconv.Quote(user), strconv.Quote(password))
	if err = settings.AtomicWrite(name, []byte(b), 0600); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}
func (r *Runtime) query(ctx context.Context, kind, sql, user, password string) (string, error) {
	file, e := r.clientFile(kind, user, password)
	if e != nil {
		return "", e
	}
	defer os.Remove(file)
	return Run(ctx, r.Path("soft", "mysql", settings.DatabaseVersion(kind), "bin", "mysql.exe"), sql, "--defaults-file="+file, "--protocol=TCP", "--connect-timeout=10", "--batch")
}
func (r *Runtime) prepareDatabase(ctx context.Context, s *settings.Site) error {
	if err := os.MkdirAll(filepath.Join(s.Directory, "storage"), 0700); err != nil {
		return err
	}
	if s.Database == "none" {
		return nil
	}
	if s.Database == "sqlite" {
		_, err := Run(ctx, r.Path("soft", "php", r.InternalPHP(), "php.exe"), "", "-c", r.Path("soft", "php", r.InternalPHP(), "php.ini"), r.Path("soft", "db-manager", "bootstrap.php"), "--site", s.ID)
		return err
	}
	if !settings.ValidDatabase(s.DatabaseName) {
		return errors.New("invalid database name")
	}
	sql := "CREATE DATABASE IF NOT EXISTS `" + s.DatabaseName + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;\n"
	if s.DatabaseUser != nil {
		user := *s.DatabaseUser
		if !regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`).MatchString(user) || settings.OneOf(strings.ToLower(user), "root", "mysql.sys", "mysql.session", "mysql.infoschema") || s.DatabasePassword == nil {
			return errors.New("invalid project database user")
		}
		for _, host := range []string{"localhost", "127.0.0.1"} {
			account := sqlText(user) + "@" + sqlText(host)
			sql += "CREATE USER IF NOT EXISTS " + account + " IDENTIFIED BY " + sqlText(*s.DatabasePassword) + ";\nALTER USER " + account + " IDENTIFIED BY " + sqlText(*s.DatabasePassword) + ";\nGRANT ALL PRIVILEGES ON `" + s.DatabaseName + "`.* TO " + account + ";\n"
		}
	}
	_, err := r.query(ctx, s.Database, sql, r.Settings.MySQLUser, r.Settings.DatabasePassword(s.Database))
	return err
}

// Query runs SQL as the panel's database administrator. Credentials travel in
// a private client file, never on the command line or in the returned text.
func (r *Runtime) Query(ctx context.Context, kind, sql string) (string, error) {
	return r.query(ctx, kind, sql, r.Settings.MySQLUser, r.Settings.DatabasePassword(kind))
}
