package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
)

const fastcgiParams = `fastcgi_param QUERY_STRING $query_string;
fastcgi_param REQUEST_METHOD $request_method;
fastcgi_param CONTENT_TYPE $content_type;
fastcgi_param CONTENT_LENGTH $content_length;
fastcgi_param SCRIPT_NAME $fastcgi_script_name;
fastcgi_param REQUEST_URI $request_uri;
fastcgi_param DOCUMENT_URI $document_uri;
fastcgi_param DOCUMENT_ROOT $document_root;
fastcgi_param SERVER_PROTOCOL $server_protocol;
fastcgi_param REQUEST_SCHEME $scheme;
fastcgi_param HTTPS $https if_not_empty;
fastcgi_param GATEWAY_INTERFACE CGI/1.1;
fastcgi_param SERVER_SOFTWARE nginx/$nginx_version;
fastcgi_param REMOTE_ADDR $remote_addr;
fastcgi_param REMOTE_PORT $remote_port;
fastcgi_param SERVER_ADDR $server_addr;
fastcgi_param SERVER_PORT $server_port;
fastcgi_param SERVER_NAME $server_name;
fastcgi_param REDIRECT_STATUS 200;
`

const ipv4Octet = `(?:25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])`
const ipv4Host = `^(?:` + ipv4Octet + `\.){3}` + ipv4Octet

func (r *Runtime) webBind() string {
	if r.Settings.LANAccess {
		return "0.0.0.0"
	}
	return "127.0.0.1"
}
func (r *Runtime) ensureWebFiles() error {
	for _, dir := range []string{"config", "logs", "temp"} {
		if err := os.MkdirAll(r.Path(dir), 0700); err != nil {
			return err
		}
	}
	// Component packages are distributed without their runtime directories.
	// Apache keeps balancer shared memory in its own logs directory and
	// exits during startup when it is missing.
	runtime := [][]string{{"soft", "nginx", "logs"}, {"soft", "nginx", "temp"}}
	if r.Settings.WebServer == "apache" {
		runtime = [][]string{{"soft", "apache", "2.4.39", "logs"}}
	}
	for _, parts := range runtime {
		if settings.Exists(r.Path(parts[:len(parts)-1]...)) {
			if err := os.MkdirAll(r.Path(parts...), 0700); err != nil {
				return err
			}
		}
	}
	if !settings.Exists(r.Path("config", "fastcgi_params")) {
		if err := settings.AtomicWrite(r.Path("config", "fastcgi_params"), []byte(fastcgiParams), 0600); err != nil {
			return err
		}
	}
	if !settings.Exists(r.Path("config", "mime.types")) {
		b, err := os.ReadFile(r.Path("soft", "nginx", "conf", "mime.types"))
		if err != nil {
			return err
		}
		if err = settings.AtomicWrite(r.Path("config", "mime.types"), b, 0600); err != nil {
			return err
		}
	}
	return nil
}
func (r *Runtime) shared() int {
	p := r.Settings.SharedHTTPPort
	if p == 0 {
		return 0
	}
	pid := platform.ListenerPID(p)
	// While switching between Nginx and Apache the port is still held by the
	// other web server of this installation, which is about to release it.
	// Treating that as a foreign listener would drop the shared port from
	// the new configuration until the next restart.
	if pid == 0 || r.owns("nginx", pid) || r.owns("apache", pid) {
		return p
	}
	return 0
}

// SharedPort is the shared HTTP port when this installation's web server owns it, else 0.
func (r *Runtime) SharedPort() int { return r.shared() }

// OwnsPort reports whether this installation's web server is the process
// listening on port. Another installation on the same machine may use the
// same default ports; callers must not mistake its answers for their own.
func (r *Runtime) OwnsPort(port int) bool {
	pid := platform.ListenerPID(port)
	return pid != 0 && (r.owns("nginx", pid) || r.owns("apache", pid))
}
func (r *Runtime) Rules(site *settings.Site) (string, error) {
	if !site.Enabled {
		return "location / { return 503; }", nil
	}
	if !site.UsesPHP() {
		return `location ~* \.(php[0-9]*|phtml|phar|phps)([./]|$) { deny all; }
location ~ /\. { deny all; }
location ^~ /storage/ { deny all; }
location / { try_files $uri $uri/ =404; }`, nil
	}
	var rules string
	if site.RewriteRules != nil {
		rules = *site.RewriteRules
	} else if site.Template == "yikaicms" {
		b, err := os.ReadFile(r.Path("config", "yikaicms-rewrite.conf"))
		if err != nil {
			b, err = os.ReadFile(filepath.Join(site.Directory, "deploy", "nginx-server.conf"))
			if err != nil {
				return "", fmt.Errorf("secure CMS rewrite template required: %w", err)
			}
			generated, e := CMSRewrite(string(b))
			if e != nil {
				return "", e
			}
			b = []byte(generated)
		}
		rules = string(b)
	} else {
		rules = `location / { try_files $uri $uri/ /index.php?$query_string; }
location ~ /\. { deny all; }
location ^~ /storage/ { deny all; }
location ~ \.php$ { try_files $uri =404; include fastcgi_params; fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name; fastcgi_pass 127.0.0.1:9082; }`
	}
	rules = strings.ReplaceAll(rules, "127.0.0.1:{{PHP_PORT}}", upstream(site))
	rules = strings.ReplaceAll(rules, "127.0.0.1:9082", upstream(site))
	p := 9
	if ports := r.Settings.PHPPools[PoolID(site)]; len(ports) > 0 {
		p = ports[0]
	}
	rules = strings.ReplaceAll(rules, "{{PHP_PORT}}", fmt.Sprint(p))
	rules = strings.ReplaceAll(rules, "{{FASTCGI_PARAMS}}", slash(r.Path("config", "fastcgi_params")))
	rules = strings.ReplaceAll(rules, "include fastcgi_params;", "include \""+slash(r.Path("config", "fastcgi_params"))+"\";")
	return rules, nil
}

func CMSRewrite(raw string) (string, error) {
	section := regexp.MustCompile(`# ={20,}`).Split(raw, 2)[0]
	if !strings.Contains(section, "include fastcgi_params;") || !strings.Contains(section, "127.0.0.1:9000") {
		return "", fmt.Errorf("unsupported CMS deployment template; keep the vendor secure Nginx template")
	}
	for _, path := range []string{"/config/", "/storage/", "/deploy/"} {
		if !regexp.MustCompile(`location\s+\^~\s+` + regexp.QuoteMeta(path) + `\s*\{\s*deny\s+all;`).MatchString(section) {
			return "", fmt.Errorf("CMS template does not protect %s", path)
		}
	}
	section = strings.ReplaceAll(section, "127.0.0.1:9000", "127.0.0.1:9082")
	if !strings.Contains(section, "location /admin/") {
		section += "\nlocation = /admin { return 301 /admin/; }\nlocation /admin/ { try_files $uri $uri/ =404; }\n"
	}
	return section, nil
}
func (r *Runtime) NginxConfig() (string, error) {
	var b strings.Builder
	root := slash(r.Settings.Root)
	fmt.Fprintf(&b, "worker_processes 1;\npid \"%s/temp/panel-nginx.pid\";\nerror_log \"%s/logs/panel-nginx-error.log\";\nevents { worker_connections 512; }\nhttp {\ninclude \"%s/config/mime.types\";\naccess_log \"%s/logs/panel-nginx-access.log\";\n", root, root, root, root)
	custom, _ := os.ReadFile(r.Path("config", "custom-nginx.conf"))
	for _, d := range []struct{ name, value string }{{"client_max_body_size", "160m"}, {"fastcgi_read_timeout", "600s"}, {"server_names_hash_bucket_size", "128"}, {"server_names_hash_max_size", "4096"}} {
		if !hasDirective(string(custom), d.name) {
			fmt.Fprintf(&b, "%s %s;\n", d.name, d.value)
		}
	}
	b.Write(custom)
	b.WriteByte('\n')
	emitted := map[string]bool{}
	for _, s := range r.Settings.Sites {
		if !s.UsesPHP() || !s.Enabled && s.RewriteRules == nil {
			continue
		}
		id := PoolID(s)
		if emitted[id] {
			continue
		}
		emitted[id] = true
		fmt.Fprintf(&b, "upstream %s { least_conn;\n", upstream(s))
		ports := r.Settings.PHPPools[id]
		if len(ports) == 0 {
			ports = []int{9}
		}
		for _, p := range ports {
			fmt.Fprintf(&b, "server 127.0.0.1:%d;\n", p)
		}
		b.WriteString("}\n")
	}
	shared := r.shared()
	bind := r.webBind()
	ipSite := r.Settings.IPDefaultSite()
	if shared > 0 {
		fmt.Fprintf(&b, "server { listen %s:%d default_server; return 404; }\n", bind, shared)
	}
	for _, s := range r.Settings.Sites {
		rules, err := r.Rules(s)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "server { listen %s:%d;\n", bind, s.HTTPPort)
		if shared > 0 && s.HTTPPort != shared {
			fmt.Fprintf(&b, "listen %s:%d;\n", bind, shared)
		}
		serverNames := s.Domain
		if shared > 0 && s == ipSite {
			// Quotes protect the regex's braces from Nginx's config parser.
			serverNames += ` "~` + ipv4Host + `$"`
		}
		index := "index.php index.html"
		if !s.UsesPHP() {
			index = "index.html"
		}
		fmt.Fprintf(&b, "server_name %s; root \"%s\"; index %s;\n%s\n}\n", serverNames, slash(s.Directory), index, rules)
		if s.HTTPS {
			cert, key := r.CertificatePaths(s)
			if !settings.Exists(cert) || !settings.Exists(key) {
				return "", fmt.Errorf("certificate missing for %s", s.Domain)
			}
			fmt.Fprintf(&b, "server { listen %s:%d ssl; server_name %s; root \"%s\"; index %s; ssl_certificate \"%s\"; ssl_certificate_key \"%s\"; ssl_protocols TLSv1.2 TLSv1.3;\n%s\n}\n", bind, s.HTTPSPort, s.Domain, slash(s.Directory), index, slash(cert), slash(key), rules)
		}
	}
	fmt.Fprintf(&b, `server { listen 127.0.0.1:%d; server_name localhost 127.0.0.1;
root "%s/soft/db-manager"; index index.php;
location ^~ /vendor/ { deny all; }
location ~ ^/(bootstrap|common|lang|root-config-sync|cms-admin-reset|database-transfer|phpstudy-transfer|database-scan)\.php$ { deny all; }
location ~ ^/adminer\.php/([a-z0-9_]+)/(zh|en|ja)$ { include "%s/config/fastcgi_params"; fastcgi_param SCRIPT_FILENAME "%s/soft/db-manager/adminer.php"; fastcgi_param PATH_INFO /$1/$2; fastcgi_pass 127.0.0.1:%d; }
location / { try_files $uri $uri/ =404; }
location ~ \.php$ { try_files $uri =404; include "%s/config/fastcgi_params"; fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name; fastcgi_pass 127.0.0.1:%d; }
}
}
`, r.Settings.DBManagerPort, root, root, root, r.Settings.DBFastCGIPort, root, r.Settings.DBFastCGIPort)
	return b.String(), nil
}
func hasDirective(text, name string) bool {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if strings.HasPrefix(line, name+" ") || strings.HasPrefix(line, name+"\t") {
			return true
		}
	}
	return false
}
func (r *Runtime) webCommand() (string, []string, string) {
	if r.Settings.WebServer == "apache" {
		return r.Path("soft", "apache", "2.4.39", "bin", "httpd.exe"), []string{"-f", slash(r.Path("config", "panel-apache.conf"))}, r.Path("config", "panel-apache.conf")
	}
	return r.Path("soft", "nginx", "nginx.exe"), []string{"-p", slash(r.Path("soft", "nginx")) + "/", "-c", slash(r.Path("config", "panel-nginx.conf"))}, r.Path("config", "panel-nginx.conf")
}
func (r *Runtime) Reload(ctx context.Context) error {
	if err := r.ensureWebFiles(); err != nil {
		return err
	}
	if r.Settings.IPDefaultSite() != nil && r.shared() == 0 {
		r.Log(fmt.Sprintf("IP default site unavailable: shared HTTP port %d is in use", r.Settings.SharedHTTPPort))
	}
	text, err := r.NginxConfig()
	if r.Settings.WebServer == "apache" {
		text, err = r.ApacheConfig()
	}
	if err != nil {
		return err
	}
	exe, args, path := r.webCommand()
	old, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	if err = settings.AtomicWrite(path, []byte(text), 0600); err != nil {
		return err
	}
	key := r.Settings.WebServer
	other := "nginx"
	if key == "nginx" {
		other = "apache"
	}
	restore := func() {
		if readErr == nil {
			_ = settings.AtomicWrite(path, old, 0600)
		} else {
			_ = os.Remove(path)
		}
	}
	// "nginx -t" binds every listening socket. When switching from a running
	// Apache those ports are still held, so Apache has to release them before
	// the test. A caller that reverts the setting and reloads restarts it.
	if key == "nginx" && r.Alive(other) {
		if err = r.stopProcess(ctx, other); err != nil {
			restore()
			return err
		}
	}
	if _, err = Run(ctx, exe, "", append(append([]string{}, args...), "-t")...); err != nil {
		restore()
		return err
	}
	if err = r.stopProcess(ctx, other); err != nil {
		return err
	}
	if r.Alive(key) && key == "nginx" {
		oldWorkers := []OwnedProcess{}
		for _, pid := range platform.Children(r.PID(key)) {
			ticks, path, e := platform.Identity(pid)
			if e == nil {
				oldWorkers = append(oldWorkers, OwnedProcess{Pid: pid, Started: ticks, Executable: path})
			}
		}
		_, err = Run(ctx, exe, "", append(args, "-s", "reload")...)
		if err == nil {
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				alive := false
				for _, worker := range oldWorkers {
					if platform.SameProcess(worker.Pid, worker.Started, worker.Executable) {
						alive = true
					}
				}
				if !alive {
					break
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(100 * time.Millisecond):
				}
			}
		}
		return err
	}
	if r.Alive(key) {
		if err = r.stopProcess(ctx, key); err != nil {
			return err
		}
	}
	// Right after the previous web server was stopped, its listening sockets
	// can still be closing; the new one then fails to bind and exits. That
	// is transient, so starting is retried briefly before it is reported.
	for attempt := 1; ; attempt++ {
		err = r.startWebServer(ctx, key, exe, args)
		if err == nil || attempt == 4 || r.Alive(key) || ctx.Err() != nil {
			return err
		}
		r.Log(fmt.Sprintf("%s did not stay up (attempt %d); retrying", key, attempt))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt) * time.Second):
		}
	}
}

// startWebServer starts the web server once and confirms that it listens and
// stays up. A web server can open its sockets and still exit while finishing
// its configuration; that is reported instead of a running environment.
func (r *Runtime) startWebServer(ctx context.Context, key, exe string, args []string) error {
	if err := r.start(key, exe, args...); err != nil {
		return err
	}
	if err := r.waitPort(ctx, key, r.Settings.DBManagerPort); err != nil {
		if !r.Alive(key) {
			delete(r.processes, key)
			_ = r.saveProcesses()
		}
		return err
	}
	settle := time.NewTimer(1500 * time.Millisecond)
	defer settle.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if !r.Alive(key) {
			delete(r.processes, key)
			_ = r.saveProcesses()
			return fmt.Errorf("%s exited right after starting; see %s", key, r.Path("logs"))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-settle.C:
			return nil
		case <-tick.C:
		}
	}
}
func (r *Runtime) ApacheConfig() (string, error) {
	home := slash(r.Path("soft", "apache", "2.4.39"))
	var b strings.Builder
	b.WriteString(apacheGlobal(home, slash(r.Settings.Root)))
	custom, _ := os.ReadFile(r.Path("config", "custom-apache.conf"))
	b.Write(custom)
	b.WriteByte('\n')
	seen := map[int]bool{}
	bind := r.webBind()
	listen := func(p int) {
		if !seen[p] {
			fmt.Fprintf(&b, "Listen %s:%d\n", bind, p)
			seen[p] = true
		}
	}
	for id, sites := range r.pools() {
		fmt.Fprintf(&b, "<Proxy \"balancer://%s\">\nProxySet lbmethod=bybusyness\n", upstream(sites[0]))
		for _, p := range r.Settings.PHPPools[id] {
			fmt.Fprintf(&b, "BalancerMember fcgi://127.0.0.1:%d\n", p)
		}
		b.WriteString("</Proxy>\n")
	}
	shared := r.shared()
	if shared > 0 {
		listen(shared)
		fmt.Fprintf(&b, "<VirtualHost %s:%d>\nServerName yikai-panel-default.invalid\n", bind, shared)
		if site := r.Settings.IPDefaultSite(); site != nil {
			fmt.Fprintf(&b, "DocumentRoot \"%s\"\nRewriteEngine On\nRewriteCond %%{HTTP_HOST} !%s(?::[0-9]+)?$\nRewriteRule ^ - [R=404,L]\n", slash(site.Directory), ipv4Host)
			writeApacheSite(&b, site)
		} else {
			b.WriteString("Redirect 404 /\n")
		}
		b.WriteString("</VirtualHost>\n")
	}
	for _, s := range r.Settings.Sites {
		ports := []int{s.HTTPPort}
		if shared > 0 && s.HTTPPort != shared {
			ports = append(ports, shared)
		}
		if s.HTTPS {
			ports = append(ports, s.HTTPSPort)
		}
		for _, p := range ports {
			listen(p)
			fmt.Fprintf(&b, "<VirtualHost %s:%d>\nServerName %s\nDocumentRoot \"%s\"\n", bind, p, s.Domain, slash(s.Directory))
			if s.HTTPS && p == s.HTTPSPort {
				cert, key := r.CertificatePaths(s)
				fmt.Fprintf(&b, "SSLEngine on\nSSLProtocol -all +TLSv1.2\nSSLCertificateFile \"%s\"\nSSLCertificateKeyFile \"%s\"\n", slash(cert), slash(key))
			}
			if !s.Enabled {
				b.WriteString("Redirect 503 /\n</VirtualHost>\n")
				continue
			}
			writeApacheSite(&b, s)
			b.WriteString("</VirtualHost>\n")
		}
	}
	fmt.Fprintf(&b, "Listen 127.0.0.1:%d\n<VirtualHost 127.0.0.1:%d>\nServerName localhost\nDocumentRoot \"%s\"\n<Directory \"%s\">\nOptions None\nAllowOverride None\nRequire all granted\n</Directory>\n", r.Settings.DBManagerPort, r.Settings.DBManagerPort, slash(r.Path("soft", "db-manager")), slash(r.Path("soft", "db-manager")))
	b.WriteString("<LocationMatch \"^/vendor/|^/(bootstrap|common|lang|root-config-sync|cms-admin-reset|database-transfer|phpstudy-transfer|database-scan)\\.php\">\nRequire all denied\n</LocationMatch>\n")
	b.WriteString(apachePHP(fmt.Sprintf("fcgi://127.0.0.1:%d", r.Settings.DBFastCGIPort)))
	b.WriteString("</VirtualHost>\n")
	return b.String(), nil
}
func writeApacheSite(b *strings.Builder, site *settings.Site) {
	if !site.UsesPHP() {
		fmt.Fprintf(b, "<Directory \"%s\">\nOptions None\nAllowOverride None\nRequire all granted\nDirectoryIndex disabled\nDirectoryIndex index.html\n</Directory>\n", slash(site.Directory))
		b.WriteString("<LocationMatch \"(?i)/\\.|^/storage/|\\.(php[0-9]*|phtml|phar|phps)([./]|$)\">\nRequire all denied\n</LocationMatch>\n")
		return
	}
	fmt.Fprintf(b, "<Directory \"%s\">\nOptions FollowSymLinks\nAllowOverride All\nRequire all granted\n</Directory>\n", slash(site.Directory))
	b.WriteString("<LocationMatch \"/\\.|^/storage/\">\nRequire all denied\n</LocationMatch>\n")
	if site.Template != "yikaicms" {
		b.WriteString("FallbackResource /index.php\n")
	}
	b.WriteString(apachePHP("balancer://" + upstream(site)))
}
func apachePHP(target string) string {
	return "<FilesMatch \"\\.php$\">\n<If \"-f %{REQUEST_FILENAME}\">\nSetHandler \"proxy:" + target + "/\"\n</If>\n</FilesMatch>\nProxyFCGISetEnvIf \"reqenv('SCRIPT_FILENAME') =~ m#^(?:proxy:(?:fcgi|balancer)://[^/]+)?/([A-Za-z]:/.+)$#\" SCRIPT_FILENAME \"$1\"\nProxyFCGISetEnvIf \"true\" !PATH_TRANSLATED\n"
}
func WebURL(scheme, host string, port int) string {
	if scheme == "http" && port == 80 || scheme == "https" && port == 443 {
		return scheme + "://" + host + "/"
	}
	return fmt.Sprintf("%s://%s:%d/", scheme, host, port)
}
func (r *Runtime) SiteURL(s *settings.Site) string {
	host := s.Domain
	if NeedsHosts(host) && !r.HasHosts(host) {
		host = "127.0.0.1"
	}
	if s.HTTPS {
		return WebURL("https", host, s.HTTPSPort)
	}
	if host == s.Domain && r.shared() > 0 {
		return WebURL("http", host, r.Settings.SharedHTTPPort)
	}
	return WebURL("http", host, s.HTTPPort)
}
func (r *Runtime) PortReport() string {
	var b strings.Builder
	fmt.Fprintln(&b, "Yikai Panel Go ·", r.Settings.Root)
	write := func(key string, p int) {
		pid := platform.ListenerPID(p)
		state := "free"
		if pid > 0 {
			state = platform.DescribePID(pid)
		}
		fmt.Fprintf(&b, "%-30s %-6d %s\n", key, p, state)
	}
	for _, s := range r.Settings.Sites {
		write(s.Domain, s.HTTPPort)
		if s.HTTPS {
			write(s.Domain+" HTTPS", s.HTTPSPort)
		}
	}
	for id, ports := range r.Settings.PHPPools {
		for i, p := range ports {
			write(fmt.Sprintf("php-pool-%s#%d", id, i), p)
		}
	}
	write("dbpage", r.Settings.DBManagerPort)
	write("php-db", r.Settings.DBFastCGIPort)
	write("mysql80", r.Settings.MySQL80Port)
	write("mysql57", r.Settings.MySQL57Port)
	if r.Settings.SharedHTTPPort > 0 {
		write("shared HTTP", r.Settings.SharedHTTPPort)
	}
	return b.String()
}
