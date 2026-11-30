// Package settings reads the same panel.json as the Windows .NET panel.
package settings

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Site struct {
	Starred             bool                       `json:"starred"`
	Title               string                     `json:"title"`
	Template            string                     `json:"template"`
	Enabled             bool                       `json:"enabled"`
	ID                  string                     `json:"id"`
	Domain              string                     `json:"domain"`
	Directory           string                     `json:"directory"`
	RewriteRules        *string                    `json:"rewriteRules"`
	AdminPath           string                     `json:"adminPath"`
	AdminPathSource     string                     `json:"adminPathSource"`
	AdminPathRecordedAt *string                    `json:"adminPathRecordedAt"`
	PHP                 string                     `json:"php"`
	Database            string                     `json:"database"`
	DatabaseName        string                     `json:"databaseName"`
	DatabaseUser        *string                    `json:"databaseUser"`
	DatabasePassword    *string                    `json:"databasePassword"`
	HTTPPort            int                        `json:"httpPort"`
	FastCGIPort         int                        `json:"fastCgiPort"`
	PortPinned          bool                       `json:"portPinned"`
	HTTPS               bool                       `json:"https"`
	HTTPSPort           int                        `json:"httpsPort"`
	CertificateSource   string                     `json:"certificateSource"`
	ExtensionsOn        []string                   `json:"extensionsOn"`
	ExtensionsOff       []string                   `json:"extensionsOff"`
	Extra               map[string]json.RawMessage `json:"-"`
}

// Bundled branches are the three newest supported stable branches. Older
// installed versions remain readable/runnable for existing projects only.
var BundledPHPVersions = []string{"8.4", "8.5", "8.6"}
var KnownPHPVersions = []string{"8.4", "8.5", "8.6", "8.3", "8.2", "8.0"}

func ValidPHP(version string) bool { return OneOf(version, KnownPHPVersions...) }

const PHPDisabled = "none"

func (s *Site) UsesPHP() bool { return s.PHP != PHPDisabled }

type Settings struct {
	SchemaVersion               int                        `json:"schemaVersion"`
	Root                        string                     `json:"root"`
	Language                    string                     `json:"language"`
	WebServer                   string                     `json:"webServer"`
	PHPDefault                  string                     `json:"phpDefault"`
	MySQLActive                 string                     `json:"mysqlActive"`
	AutoStart                   bool                       `json:"autoStart"`
	SkipPHPOnEnvironmentStart   bool                       `json:"skipPhpOnEnvironmentStart"`
	SkipMySQLOnEnvironmentStart bool                       `json:"skipMySQLOnEnvironmentStart"`
	MinimizeToTray              bool                       `json:"minimizeToTray"`
	Theme                       string                     `json:"theme"`
	FontSize                    float64                    `json:"fontSize"`
	CodeFont                    string                     `json:"codeFont"`
	CodeFontSize                float64                    `json:"codeFontSize"`
	LANAccess                   bool                       `json:"lanAccess"`
	SidebarWidth                int                        `json:"sidebarWidth"`
	WindowWidth                 *int                       `json:"windowWidth"`
	WindowHeight                *int                       `json:"windowHeight"`
	WindowMaximized             bool                       `json:"windowMaximized"`
	DBManagerPort               int                        `json:"dbManagerPort"`
	DBFastCGIPort               int                        `json:"dbFastCgiPort"`
	PHPPoolSize                 int                        `json:"phpPoolSize"`
	SharedHTTPPort              int                        `json:"sharedHttpPort"`
	DefaultIPSiteID             string                     `json:"defaultIPSiteId"`
	PHPPools                    map[string][]int           `json:"phpPools"`
	MySQL57Port                 int                        `json:"mysql57Port"`
	MySQL80Port                 int                        `json:"mysql80Port"`
	MySQL57PortPinned           bool                       `json:"mysql57PortPinned"`
	MySQL80PortPinned           bool                       `json:"mysql80PortPinned"`
	MySQLUser                   string                     `json:"mysqlUser"`
	MySQLPassword               string                     `json:"mysqlPassword"`
	MySQL80Password             *string                    `json:"mysql80Password"`
	MySQL57Password             *string                    `json:"mysql57Password"`
	AutoInstallCMS              bool                       `json:"autoInstallCms"`
	CMSAdminUser                string                     `json:"cmsAdminUser"`
	CMSAdminPassword            string                     `json:"cmsAdminPassword"`
	CMSPackageURL               string                     `json:"cmsPackageUrl"`
	SetupInstallPending         bool                       `json:"setupInstallPending"`
	SetupSiteName               string                     `json:"setupSiteName"`
	Sites                       []*Site                    `json:"sites"`
	Extra                       map[string]json.RawMessage `json:"-"`
}

// Unknown properties are preserved, so a newer panel's settings survive a round trip.
func decode(data []byte, target any) (map[string]json.RawMessage, error) {
	if err := json.Unmarshal(data, target); err != nil {
		return nil, err
	}
	knownData, err := json.Marshal(target)
	if err != nil {
		return nil, err
	}
	var all, known map[string]json.RawMessage
	if err = json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(knownData, &known)
	for key := range known {
		delete(all, key)
	}
	return all, nil
}
func merge(target any, extra map[string]json.RawMessage) ([]byte, error) {
	b, err := json.Marshal(target)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(b, &fields); err != nil {
		return nil, err
	}
	for k, v := range extra {
		if _, ok := fields[k]; !ok {
			fields[k] = v
		}
	}
	return json.Marshal(fields)
}

type siteJSON Site

func (s *Site) UnmarshalJSON(b []byte) error {
	v := siteJSON{Template: "yikaicms", Enabled: true, PHP: "8.2", Database: "mysql80", HTTPPort: 8081, FastCGIPort: 9082, CertificateSource: "auto"}
	extra, err := decode(b, &v)
	*s = Site(v)
	s.Extra = extra
	return err
}
func (s Site) MarshalJSON() ([]byte, error) { return merge(siteJSON(s), s.Extra) }

type settingsJSON Settings

func (s *Settings) UnmarshalJSON(b []byte) error {
	v := settingsJSON(*Defaults(""))
	extra, err := decode(b, &v)
	*s = Settings(v)
	s.Extra = extra
	return err
}
func (s Settings) MarshalJSON() ([]byte, error) { return merge(settingsJSON(s), s.Extra) }

func Defaults(root string) *Settings {
	return &Settings{Root: root, SchemaVersion: 2, Language: "zh", WebServer: "nginx", PHPDefault: "8.6", MySQLActive: "mysql80", MinimizeToTray: true, Theme: "light", FontSize: 10, CodeFont: "Consolas", CodeFontSize: 10, SidebarWidth: 360, DBManagerPort: 8878, DBFastCGIPort: 9084, PHPPoolSize: 4, SharedHTTPPort: 80, PHPPools: map[string][]int{}, MySQL57Port: 3307, MySQL80Port: 3308, MySQLUser: "root", MySQLPassword: "123456", AutoInstallCMS: true, CMSAdminUser: "admin", CMSAdminPassword: "admin888", CMSPackageURL: "https://down.yikai.cn/soft/yikaicms/yikaicms-latest.zip", Sites: []*Site{}}
}

// Load never writes: even diagnostics against an existing installation are read-only.
func Load(root string) (*Settings, error) {
	full, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	s := Defaults(full)
	b, err := os.ReadFile(filepath.Join(full, "config", "panel.json"))
	if err == nil {
		if err = json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), s); err != nil {
			return nil, fmt.Errorf("panel.json: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	s.Root = full
	if s.SchemaVersion < 2 {
		s.SchemaVersion = 2
	}
	if s.SchemaVersion > 2 {
		return nil, fmt.Errorf("unsupported configuration schema %d", s.SchemaVersion)
	}
	if !OneOf(s.Language, "zh", "en", "ja") {
		s.Language = "zh"
	}
	if !OneOf(s.WebServer, "nginx", "apache") {
		return nil, errors.New("invalid webServer")
	}
	s.FontSize = max(9, min(13, s.FontSize))
	s.PHPPoolSize = max(1, min(16, s.PHPPoolSize))
	if s.PHPPools == nil {
		s.PHPPools = map[string][]int{}
	}
	if s.Sites == nil {
		s.Sites = []*Site{}
	}
	for _, v := range append([]string{s.PHPDefault}, KnownPHPVersions...) {
		if Exists(filepath.Join(full, "soft", "php", v, "php-cgi.exe")) {
			s.PHPDefault = v
			break
		}
	}
	if err = s.Validate(); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Settings) Path() string { return filepath.Join(s.Root, "config", "panel.json") }
func (s *Settings) Save() error {
	if err := s.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(s.Path(), append(b, '\n'), 0600)
}
func AtomicWrite(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".panel-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(name, path)
}
func Backup(path, root string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(root, "backups", "go-"+time.Now().Format("20060102-150405.000000000")+"-"+filepath.Base(path)), b, 0600)
}
func Exists(path string) bool { _, err := os.Stat(path); return err == nil }
func OneOf(s string, options ...string) bool {
	for _, v := range options {
		if v == s {
			return true
		}
	}
	return false
}

var domainRE = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{1,62}$`)
var idRE = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]{0,253}$`)
var dbRE = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func ValidDomain(v string) bool { return len(v) <= 253 && domainRE.MatchString(v) }
func ValidDatabase(v string) bool {
	return dbRE.MatchString(v) && !OneOf(strings.ToLower(v), "mysql", "sys", "information_schema", "performance_schema")
}
func (s *Settings) Validate() error {
	if !filepath.IsAbs(s.Root) || strings.ContainsAny(s.Root, "\"\r\n\x00") {
		return errors.New("invalid installation root")
	}
	if !ValidPHP(s.PHPDefault) || !OneOf(s.MySQLActive, "mysql57", "mysql80") {
		return errors.New("unsupported default runtime")
	}
	if s.SharedHTTPPort < 0 || s.SharedHTTPPort > 65535 {
		return errors.New("invalid shared HTTP port")
	}
	reserved := map[int]string{}
	for i, p := range []int{s.DBManagerPort, s.DBFastCGIPort, s.MySQL57Port, s.MySQL80Port} {
		if p < 1 || p > 65535 {
			return errors.New("invalid service port")
		}
		if _, ok := reserved[p]; ok {
			return errors.New("duplicate service port")
		}
		reserved[p] = fmt.Sprint(i)
	}
	if s.DefaultIPSiteID != "" {
		if s.SharedHTTPPort == 0 {
			return errors.New("an IP default site needs a shared HTTP port")
		}
		if _, conflict := reserved[s.SharedHTTPPort]; conflict {
			return errors.New("shared HTTP port conflicts with a service port")
		}
	}
	for _, ports := range s.PHPPools {
		for _, p := range ports {
			if p < 1 || p > 65535 {
				return errors.New("invalid PHP pool port")
			}
		}
	}
	ids, domains := map[string]bool{}, map[string]bool{}
	for _, v := range s.Sites {
		if v == nil {
			return errors.New("null site")
		}
		if !idRE.MatchString(v.ID) || ids[v.ID] {
			return fmt.Errorf("invalid or duplicate site ID: %s", v.ID)
		}
		ids[v.ID] = true
		if !ValidDomain(v.Domain) || domains[strings.ToLower(v.Domain)] {
			return fmt.Errorf("invalid or duplicate domain: %s", v.Domain)
		}
		domains[strings.ToLower(v.Domain)] = true
		if (v.UsesPHP() && !ValidPHP(v.PHP)) || !OneOf(v.Database, "mysql57", "mysql80", "sqlite", "none") {
			return fmt.Errorf("unsupported runtime for %s", v.Domain)
		}
		if !filepath.IsAbs(v.Directory) || strings.ContainsAny(v.Directory, "\"\r\n\x00") {
			return fmt.Errorf("invalid directory for %s", v.Domain)
		}
		if v.HTTPPort < 1 || v.HTTPPort > 65535 || v.HTTPS && (v.HTTPSPort < 1 || v.HTTPSPort > 65535) {
			return fmt.Errorf("invalid port for %s", v.Domain)
		}
		if _, ok := reserved[v.HTTPPort]; ok && v.HTTPPort != s.SharedHTTPPort {
			return fmt.Errorf("HTTP port conflict for %s", v.Domain)
		}
		reserved[v.HTTPPort] = v.Domain
		if v.HTTPS {
			if s.DefaultIPSiteID != "" && v.HTTPSPort == s.SharedHTTPPort {
				return fmt.Errorf("shared HTTP port conflicts with HTTPS for %s", v.Domain)
			}
			if _, ok := reserved[v.HTTPSPort]; ok {
				return fmt.Errorf("HTTPS port conflict for %s", v.Domain)
			}
			reserved[v.HTTPSPort] = v.Domain
		}
		if OneOf(v.Database, "mysql57", "mysql80") && !ValidDatabase(v.DatabaseName) {
			return fmt.Errorf("invalid database name for %s", v.Domain)
		}
	}
	return nil
}

// IPDefaultSite returns the enabled project selected for direct IPv4 access.
func (s *Settings) IPDefaultSite() *Site {
	if s.DefaultIPSiteID != "" {
		for _, site := range s.Sites {
			if site.ID == s.DefaultIPSiteID && site.Enabled {
				return site
			}
		}
	}
	return nil
}
func (s *Settings) Find(id string) (*Site, error) {
	for _, v := range s.Sites {
		if v.ID == id || strings.EqualFold(v.Domain, id) {
			return v, nil
		}
	}
	return nil, fmt.Errorf("unknown project: %s", id)
}
func (s *Settings) DatabasePort(kind string) int {
	if kind == "mysql57" {
		return s.MySQL57Port
	}
	return s.MySQL80Port
}
func (s *Settings) DatabasePassword(kind string) string {
	p := s.MySQL80Password
	if kind == "mysql57" {
		p = s.MySQL57Password
	}
	if p != nil {
		return *p
	}
	return s.MySQLPassword
}
func DatabaseVersion(kind string) string {
	if kind == "mysql57" {
		return "5.7"
	}
	return "8.0"
}
func DatabaseName(id string) string {
	if len(id) > 60 {
		h := sha256.Sum256([]byte(id))
		return fmt.Sprintf("%s_%x", id[:48], h[:4])
	}
	return id
}
