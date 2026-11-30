package engine

import (
	"fmt"
	"strings"
)

// ApacheModules is the module set of the .NET panel 0.9.3 plus the TLS
// session cache. Projects carry .htaccess files written against that set
// (Header, Expires*, AddOutputFilterByType, Order/Deny, SetEnv, IfVersion),
// and mod_autoindex decides how a directory without an index file answers.
// A smaller set changes how existing sites respond after an upgrade.
var ApacheModules = []string{
	"access_compat", "alias", "auth_basic", "authn_core", "authn_file",
	"authz_core", "authz_groupfile", "authz_host", "authz_user", "autoindex",
	"deflate", "dir", "env", "expires", "filter", "headers", "log_config",
	"mime", "proxy", "proxy_fcgi", "proxy_balancer", "lbmethod_bybusyness",
	"slotmem_shm", "socache_shmcb", "rewrite", "setenvif", "ssl", "version",
}

// apacheServerSettings are the server-wide directives of the .NET panel, in
// its order. Upload limits, long requests and logging therefore behave the
// same under either panel.
const apacheServerSettings = `AcceptFilter http none
AcceptFilter https none
EnableSendfile Off
EnableMMAP Off
ThreadsPerChild 64
Timeout 600
ProxyTimeout 600
LimitRequestBody 167772160
KeepAlive On
ServerTokens Prod
LogFormat "%h %l %u %t \"%r\" %>s %b \"%{Referer}i\" \"%{User-Agent}i\"" combined
`

const apacheRootRules = `<Directory />
Options FollowSymLinks
AllowOverride None
Require all denied
</Directory>
<Files ".ht*">
Require all denied
</Files>
`

// apacheGlobal renders everything that precedes the user's custom
// configuration and the virtual hosts. home is the Apache directory and root
// the installation root, both with forward slashes.
func apacheGlobal(home, root string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ServerRoot \"%s\"\nServerName localhost\n", home)
	fmt.Fprintf(&b, "PidFile \"%s/temp/panel-apache.pid\"\nDefaultRuntimeDir \"%s/temp\"\n", root, root)
	fmt.Fprintf(&b, "ErrorLog \"%s/logs/panel-apache-error.log\"\nLogLevel warn\n", root)
	for _, m := range ApacheModules {
		fmt.Fprintf(&b, "LoadModule %s_module modules/mod_%s.so\n", m, m)
	}
	fmt.Fprintf(&b, "TypesConfig \"%s/conf/mime.types\"\n", home)
	b.WriteString(apacheServerSettings)
	fmt.Fprintf(&b, "CustomLog \"%s/logs/panel-apache-access.log\" combined\nDirectoryIndex index.php index.html\n", root)
	b.WriteString(apacheRootRules)
	return b.String()
}
