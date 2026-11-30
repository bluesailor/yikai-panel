package engine

import (
	"archive/zip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func testRuntime(t *testing.T) *Runtime { t.Helper(); return New(settings.Defaults(t.TempDir())) }

func TestProjectDatabaseRequirements(t *testing.T) {
	mysql80 := &settings.Site{Enabled: true, Database: "mysql80"}
	mysql57 := &settings.Site{Enabled: true, Database: "mysql57"}
	for _, test := range []struct {
		name           string
		sites          []*settings.Site
		want80, want57 bool
	}{
		{name: "SQLite and a disabled MySQL project", sites: []*settings.Site{{Enabled: true, Database: "sqlite"}, {Database: "mysql80"}}},
		{name: "MySQL 8.0 only", sites: []*settings.Site{mysql80}, want80: true},
		{name: "MySQL 5.7 only", sites: []*settings.Site{mysql57}, want57: true},
		{name: "projects using both", sites: []*settings.Site{mysql80, mysql57}, want80: true, want57: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			needed := projectDatabases(test.sites)
			if needed["mysql80"] != test.want80 || needed["mysql57"] != test.want57 {
				t.Fatalf("unexpected MySQL requirements: %v", needed)
			}
		})
	}
}

func TestScanPreservesProjectFiles(t *testing.T) {
	r := testRuntime(t)
	root := r.Path("wwwroot")
	for _, name := range []string{"demo.yikai", "my_shop-2", ".git", "中文", "invalid space", "same", "same.localhost"} {
		path := filepath.Join(root, name)
		_ = os.MkdirAll(path, 0700)
		_ = os.WriteFile(filepath.Join(path, "index.php"), []byte("original "+name), 0600)
	}
	result, e := r.Scan(context.Background(), root, "8.2", true)
	if e != nil {
		t.Fatal(e)
	}
	if len(result.Added) != 3 {
		t.Fatalf("added %d, skipped %+v", len(result.Added), result.Skipped)
	}
	for _, site := range result.Added {
		b, _ := os.ReadFile(filepath.Join(site.Directory, "index.php"))
		if !strings.HasPrefix(string(b), "original ") {
			t.Fatal("scan overwrote content")
		}
		if settings.Exists(filepath.Join(site.Directory, "storage")) {
			t.Fatal("scan modified project")
		}
		if site.Enabled {
			t.Fatal("registered site enabled")
		}
	}
	next, e := r.Scan(context.Background(), root, "8.2", true)
	if e != nil || len(next.Added) != 0 {
		t.Fatal("scan not idempotent", e)
	}
}
func TestCreateValidationAndImport(t *testing.T) {
	r := testRuntime(t)
	ctx := context.Background()
	for _, o := range []CreateOptions{{Name: "bad name", Template: "php", Database: "sqlite"}, {Name: "demo", Template: "yikaicms", PHP: "8.0"}, {Name: "demo", Template: "wordpress", Database: "sqlite"}, {Name: "demo", Template: "php", Database: "mysql80", DatabaseName: "mysql"}, {Name: "demo", Template: "php", HTTPPort: 70000}} {
		if _, err := r.Create(ctx, o); err == nil {
			t.Fatal("invalid create accepted")
		}
	}
	if settings.Exists(r.Path("wwwroot")) {
		t.Fatal("validation left files")
	}
	site, e := r.Create(ctx, CreateOptions{Name: "hello", Template: "php", Database: "sqlite", NoInstall: true})
	if e != nil {
		t.Fatal(e)
	}
	if site.Domain != "hello.localhost" || site.Enabled {
		t.Fatal(site)
	}
	if _, e = r.Create(ctx, CreateOptions{Name: "hello", Template: "php", Database: "sqlite"}); e == nil {
		t.Fatal("duplicate accepted")
	}
	source := filepath.Join(t.TempDir(), "existing")
	_ = os.MkdirAll(source, 0700)
	_ = os.WriteFile(filepath.Join(source, "index.php"), []byte("unchanged"), 0600)
	_, e = r.Create(ctx, CreateOptions{Name: "existing", Template: "import", Database: "none", Directory: source})
	if e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(filepath.Join(source, "index.php"))
	if string(b) != "unchanged" {
		t.Fatal("import modified files")
	}
}
func TestPinnedPortConflictLeavesNoFiles(t *testing.T) {
	r := testRuntime(t)
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	_, e = r.Create(context.Background(), CreateOptions{Name: "conflict", Template: "php", Database: "sqlite", HTTPPort: l.Addr().(*net.TCPAddr).Port})
	if e == nil || !strings.Contains(e.Error(), "in use") {
		t.Fatal(e)
	}
	if settings.Exists(r.Path("wwwroot")) {
		t.Fatal("failed create left files")
	}
}
func TestHostsPreserveAndConflict(t *testing.T) {
	sites := []*settings.Site{{Domain: "test.yikai"}, {Domain: "demo.localhost"}}
	original := "127.0.0.1 localhost\r\n# user comment\r\n"
	text, e := HostsContents(original, sites)
	if e != nil || !strings.Contains(text, "# user comment") || strings.Contains(text, "127.0.0.1 demo.localhost") {
		t.Fatal(text, e)
	}
	again, e := HostsContents(text, sites)
	if e != nil || text != again {
		t.Fatal("not idempotent")
	}
	if _, e = HostsContents("10.0.0.1 test.yikai\n", sites); e == nil {
		t.Fatal("conflicting entry accepted")
	}
}
func TestExtractZIPRejectsTraversalAndLinks(t *testing.T) {
	for _, name := range []string{"../escape.php", `..\escape.php`, "/root.php", "D:/escape.php", "a:stream"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			archive := filepath.Join(root, "x.zip")
			f, _ := os.Create(archive)
			z := zip.NewWriter(f)
			w, _ := z.Create(name)
			_, _ = w.Write([]byte("bad"))
			_ = z.Close()
			_ = f.Close()
			if err := ExtractZIP(archive, filepath.Join(root, "out")); err == nil {
				t.Fatal("unsafe zip accepted")
			}
		})
	}
}
func TestExtractZIPAndCopyTree(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "x.zip")
	f, _ := os.Create(archive)
	z := zip.NewWriter(f)
	w, _ := z.Create("nested/index.php")
	_, _ = w.Write([]byte("<?php echo 1;"))
	_ = z.Close()
	_ = f.Close()
	src := filepath.Join(root, "out")
	if e := ExtractZIP(archive, src); e != nil {
		t.Fatal(e)
	}
	if e := CopyTree(src, filepath.Join(src, "nested", "copy")); e == nil {
		t.Fatal("recursive copy accepted")
	}
	dest := filepath.Join(root, "copied")
	if e := CopyTree(src, dest); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(filepath.Join(dest, "nested", "index.php"))
	if string(b) != "<?php echo 1;" {
		t.Fatal("content mismatch")
	}
}
func TestCertificateGenerationAndKeyMatch(t *testing.T) {
	r := testRuntime(t)
	site := &settings.Site{ID: "test", Domain: "test.localhost", Directory: r.Path("wwwroot", "test"), Template: "php", PHP: "8.2", Database: "sqlite", HTTPPort: 8081, CertificateSource: "auto"}
	r.Settings.Sites = append(r.Settings.Sites, site)
	if e := r.ConfigureHTTPS(context.Background(), site, true, "auto", "", "", false); e != nil {
		t.Fatal(e)
	}
	cert, key := r.CertificatePaths(site)
	pair, e := tls.LoadX509KeyPair(cert, key)
	if e != nil {
		t.Fatal(e)
	}
	leaf, _ := x509.ParseCertificate(pair.Certificate[0])
	if e = leaf.VerifyHostname(site.Domain); e != nil {
		t.Fatal(e)
	}
	if e = leaf.VerifyHostname("127.0.0.1"); e != nil {
		t.Fatal(e)
	}
	old, _ := os.ReadFile(cert)
	if e = r.ConfigureHTTPS(context.Background(), site, true, "auto", "", "", false); e != nil {
		t.Fatal(e)
	}
	now, _ := os.ReadFile(cert)
	if string(old) != string(now) {
		t.Fatal("certificate changed without renew")
	}
	site.HTTPPort = 0
	if e = r.ConfigureHTTPS(context.Background(), site, true, "auto", "", "", true); e == nil {
		t.Fatal("invalid settings accepted during renewal")
	}
	rolledBack, _ := os.ReadFile(cert)
	if string(rolledBack) != string(old) {
		t.Fatal("failed renewal replaced existing certificate")
	}
	site.HTTPPort = 8081
	if e = r.ConfigureHTTPS(context.Background(), site, false, "auto", "", "", false); e != nil || site.HTTPS {
		t.Fatal(e)
	}
}
func TestBundledToolsDontOverwriteModifiedFiles(t *testing.T) {
	r := testRuntime(t)
	if e := r.EnsureTools(); e != nil {
		t.Fatal(e)
	}
	for _, removed := range []string{"phpstudy-transfer.php", "database-transfer.php", "database-scan.php"} {
		if settings.Exists(r.Path("soft", "db-manager", removed)) {
			t.Fatalf("removed importer bundled: %s", removed)
		}
	}
	file := r.Path("soft", "db-manager", "common.php")
	original, _ := os.ReadFile(file)
	_ = os.WriteFile(file, []byte("local changes"), 0600)
	if e := r.EnsureTools(); e == nil {
		t.Fatal("modified tool was accepted")
	}
	after, _ := os.ReadFile(file)
	if string(after) != "local changes" {
		t.Fatal("modified tool overwritten")
	}
	_ = os.WriteFile(file, original, 0600)
	if e := r.EnsureTools(); e != nil {
		t.Fatal(e)
	}
}
func TestNginxSecurityAndPools(t *testing.T) {
	r := testRuntime(t)
	s := &settings.Site{ID: "test", Domain: "test.localhost", Directory: r.Path("site"), Template: "php", Enabled: true, PHP: "8.2", HTTPPort: 18081, Database: "sqlite"}
	r.Settings.Sites = []*settings.Site{s}
	r.Settings.PHPPools[PoolID(s)] = []int{19100, 19101}
	r.Settings.SharedHTTPPort = 0
	text, e := r.NginxConfig()
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{"least_conn", "server 127.0.0.1:19100", "server 127.0.0.1:19101", `location ~ /\. { deny all; }`, `location ^~ /storage/ { deny all; }`, "try_files $uri =404", "root-config-sync|cms-admin-reset", "listen 127.0.0.1:8878"} {
		if !strings.Contains(text, want) {
			t.Error("missing", want)
		}
	}
	r.Settings.LANAccess = true
	text, e = r.NginxConfig()
	if e != nil || !strings.Contains(text, "listen 0.0.0.0:18081") || !strings.Contains(text, "listen 127.0.0.1:8878") {
		t.Fatal("LAN leaked manager", e)
	}
	s.Template = "yikaicms"
	if _, e = r.NginxConfig(); e == nil {
		t.Fatal("missing secure template accepted")
	}
}
func TestExtensionsAndSQLQuote(t *testing.T) {
	text, e := ApplyExtensions(";extension=curl\nextension=mysqli\n", []string{"curl"}, nil)
	if e != nil || !strings.Contains(text, "\nextension=mysqli") || strings.Contains(text, ";extension=curl") {
		t.Fatal(text, e)
	}
	if _, e = ApplyExtensions("", nil, []string{"mysqli"}); e == nil {
		t.Fatal("disabled required extension")
	}
	if _, e = ApplyExtensions("", []string{"x\r\nextension=bad"}, nil); e == nil {
		t.Fatal("accepted injection")
	}
	if sqlText("a'b\\c") != `'a\'b\\c'` {
		t.Fatal(sqlText("a'b\\c"))
	}
}
func TestAdoptRejectsForgedIdentity(t *testing.T) {
	r := testRuntime(t)
	b, _ := json.Marshal([]OwnedProcess{{Key: "mysql80", Pid: os.Getpid(), Started: 1, Executable: os.Args[0]}})
	_ = settings.AtomicWrite(r.Path("temp", "panel-processes.json"), b, 0600)
	if e := r.Adopt(); e != nil {
		t.Fatal(e)
	}
	if len(r.Processes()) != 0 {
		t.Fatal("forged process adopted")
	}
}
func TestDetectVersionsAndHostBoundary(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "config", "version.php")
	_ = settings.AtomicWrite(p, []byte("<?php define('CMS_VERSION', '2.1.3');"), 0600)
	kind, v := DetectVersion(root)
	if kind != "YikaiCMS" || v != "2.1.3" {
		t.Fatal(kind, v)
	}
	for _, bad := range []string{"https://evilwordpress.org/a.zip", "https://wordpress.org.evil/a.zip", "http://wordpress.org/a.zip"} {
		if httpsHost(bad, "wordpress.org", true) {
			t.Fatal(bad)
		}
	}
	if !httpsHost("https://ja.wordpress.org/a.zip", "wordpress.org", true) {
		t.Fatal("official subdomain rejected")
	}
	if compareVersion("2.1.10", "2.1.3") <= 0 {
		t.Fatal("version comparison")
	}
}

func TestOfficialPHPBranchesAndLegacyFallback(t *testing.T) {
	r := testRuntime(t)
	for _, version := range settings.BundledPHPVersions {
		if err := settings.AtomicWrite(r.Path("soft", "php", version, "php-cgi.exe"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if r.InternalPHP() != "8.4" {
		t.Fatal("database tools should prefer PHP 8.4")
	}
	versions := r.InstalledPHPVersions()
	if strings.Join(versions, ",") != "8.4,8.5,8.6" {
		t.Fatal(versions)
	}
	r2 := testRuntime(t)
	if err := settings.AtomicWrite(r2.Path("soft", "php", "8.2", "php-cgi.exe"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if r2.InternalPHP() != "8.2" {
		t.Fatal("legacy-only install lost compatibility")
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "preparation", "go", "php-components.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Components []struct {
			Branch        string
			Source        string
			ArchiveSha256 string
		}
	}
	if err = json.Unmarshal(b, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Components) != 3 {
		t.Fatal("expected exactly three bundled PHP branches")
	}
	for i, c := range manifest.Components {
		if c.Branch != settings.BundledPHPVersions[i] || !strings.HasPrefix(c.Source, "https://downloads.php.net/~windows/releases/") || !strings.Contains(c.Source, "-nts-Win32-") || len(c.ArchiveSha256) != 64 {
			t.Fatalf("invalid PHP component: %+v", c)
		}
	}
}

func TestWebRuntimeDirectoriesAreCreated(t *testing.T) {
	r := testRuntime(t)
	for _, file := range []string{r.Path("soft", "nginx", "conf", "mime.types"), r.Path("soft", "apache", "2.4.39", "bin", "httpd.exe")} {
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("stub"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.ensureWebFiles(); err != nil {
		t.Fatal(err)
	}
	if !settings.Exists(r.Path("soft", "nginx", "logs")) || !settings.Exists(r.Path("soft", "nginx", "temp")) || settings.Exists(r.Path("soft", "apache", "2.4.39", "logs")) {
		t.Fatal("nginx runtime directories were not prepared")
	}
	r.Settings.WebServer = "apache"
	if err := r.ensureWebFiles(); err != nil {
		t.Fatal(err)
	}
	if !settings.Exists(r.Path("soft", "apache", "2.4.39", "logs")) {
		t.Fatal("Apache logs directory, needed for balancer shared memory, was not prepared")
	}
}

// The generated Apache configuration must offer what the .NET panel offered,
// or existing projects answer differently after an upgrade.
func TestApacheConfigMatchesLegacyServerSettings(t *testing.T) {
	r := testRuntime(t)
	r.Settings.WebServer = "apache"
	if err := os.MkdirAll(r.Path("config"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Path("config", "custom-apache.conf"), []byte("# owner settings\nLimitRequestBody 1048576\n"), 0600); err != nil {
		t.Fatal(err)
	}
	text, err := r.ApacheConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, module := range []string{"access_compat", "alias", "auth_basic", "authn_core", "authn_file", "authz_core", "authz_groupfile", "authz_host", "authz_user", "autoindex", "deflate", "dir", "env", "expires", "filter", "headers", "log_config", "mime", "proxy", "proxy_fcgi", "proxy_balancer", "lbmethod_bybusyness", "slotmem_shm", "rewrite", "setenvif", "ssl", "version"} {
		if !strings.Contains(text, "LoadModule "+module+"_module modules/mod_"+module+".so\n") {
			t.Fatalf("module of the .NET panel is not loaded: %s", module)
		}
	}
	for _, directive := range []string{"DefaultRuntimeDir \"", "LogLevel warn\n", "AcceptFilter http none\n", "EnableSendfile Off\n", "EnableMMAP Off\n", "ThreadsPerChild 64\n", "Timeout 600\n", "ProxyTimeout 600\n", "LimitRequestBody 167772160\n", "KeepAlive On\n", "ServerTokens Prod\n", "/logs/panel-apache-access.log\" combined\n", "DirectoryIndex index.php index.html\n", "<Directory />\nOptions FollowSymLinks\nAllowOverride None\nRequire all denied\n"} {
		if !strings.Contains(text, directive) {
			t.Fatalf("server setting of the .NET panel is missing: %q", directive)
		}
	}
	defaults, custom, hosts := strings.Index(text, "LimitRequestBody 167772160"), strings.Index(text, "LimitRequestBody 1048576"), strings.Index(text, "<VirtualHost")
	if custom < defaults || hosts < custom {
		t.Fatal("custom Apache settings must follow the defaults and precede the virtual hosts")
	}
}
