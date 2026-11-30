//go:build windows

// Package migrate moves an existing installation of the .NET panel (0.9.3
// and earlier, YikaiLocal.exe) to the Go panel in place.
//
// The two panels share panel.json (schema 2), the process ledger, the
// operation lock and every component directory, so project settings, site
// files, MySQL data directories, SQLite files and certificates are reused
// where they are. Nothing is converted. The migration therefore consists of
// a backup, a clean stop, a verified start under the Go engine, and a
// rollback that hands the same directories back to the old executable.
//
// Reports and progress lines carry counts and file names of the panel's own
// files only. Passwords, project names, domains and site content are never
// printed; per-project detail stays in the state file inside the
// installation's own backups directory.
package migrate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/bluesailor/yikai-panel/internal/version"
)

const (
	LegacyExe = "YikaiLocal.exe"
	GoExe     = "YikaiPanel-Go.exe"

	ModeLegacy = "legacy" // first hand-over from the .NET panel
	ModeUpdate = "update" // Go panel replaced by a newer Go panel

	PhasePreparing  = "preparing"
	PhasePrepared   = "prepared"
	PhaseCompleted  = "completed"
	PhaseRolledBack = "rolled-back"
)

// Inventory is a read-only description of an installation. It deliberately
// holds aggregates only.
type Inventory struct {
	Root                    string           `json:"root"`
	Target                  string           `json:"target"`
	LegacyVersion           string           `json:"legacyVersion"`
	LegacyPresent           bool             `json:"legacyPresent"`
	GoPresent               bool             `json:"goPresent"`
	MigrationPhase          string           `json:"migrationPhase"`
	Mode                    string           `json:"mode"`
	SchemaVersion           int              `json:"schemaVersion"`
	WebServer               string           `json:"webServer"`
	PHPDefault              string           `json:"phpDefault"`
	MySQLActive             string           `json:"mysqlActive"`
	Projects                int              `json:"projects"`
	ProjectsEnabled         int              `json:"projectsEnabled"`
	PHPUsed                 map[string]int   `json:"phpUsed"`
	PHPInstalled            []string         `json:"phpInstalled"`
	PHPLegacyInUse          []string         `json:"phpLegacyInUse"`
	Databases               map[string]int   `json:"databases"`
	HTTPSProjects           int              `json:"httpsProjects"`
	CertificateFiles        int              `json:"certificateFiles"`
	ExternalDirectories     int              `json:"externalDirectories"`
	MissingDirectories      int              `json:"missingDirectories"`
	InaccessibleDirectories int              `json:"inaccessibleDirectories"`
	LinkedDirectories       int              `json:"linkedDirectories"`
	SQLiteFiles             int              `json:"sqliteFiles"`
	SQLiteBytes             int64            `json:"sqliteBytes"`
	DataBytes               map[string]int64 `json:"dataBytes"`
	ConfigFiles             int              `json:"configFiles"`
	BackupEntries           int              `json:"backupEntries"`
	Running                 []string         `json:"running"`
	LegacyPanelRunning      bool             `json:"legacyPanelRunning"`
	GoPanelRunning          bool             `json:"goPanelRunning"`
	FreeBytes               int64            `json:"freeBytes"`
	BackupBytesNeeded       int64            `json:"backupBytesNeeded"`
	Blockers                []string         `json:"blockers"`
	Warnings                []string         `json:"warnings"`
}

type fileMark struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Backup string `json:"backup,omitempty"`
}
type dirMark struct {
	Files  int   `json:"files"`
	Bytes  int64 `json:"bytes"`
	Copied bool  `json:"copied"`
}

// State is persisted as state.json inside the migration backup directory.
type State struct {
	Target                string              `json:"target"`
	From                  string              `json:"from"`
	Mode                  string              `json:"mode"`
	Phase                 string              `json:"phase"`
	Created               string              `json:"created"`
	Updated               string              `json:"updated"`
	Directory             string              `json:"directory"`
	DataBackup            string              `json:"dataBackup"`
	WasRunning            []string            `json:"wasRunning"`
	LegacyPanelWasRunning bool                `json:"legacyPanelWasRunning"`
	GoPanelWasRunning     bool                `json:"goPanelWasRunning"`
	Config                map[string]fileMark `json:"config"`
	Panel                 map[string]fileMark `json:"panel"`
	SQLite                map[string]fileMark `json:"sqlite"`
	Data                  map[string]dirMark  `json:"data"`
	MySQL                 map[string]string   `json:"mysql"`
	MySQLTables           map[string]int      `json:"mysqlTables"`
	MySQLSkipped          map[string][]string `json:"mysqlSkipped"`
	Probes                map[string]int      `json:"probes"`
	// ProbeChanges lists, per project id, the HTTP status before and after
	// for projects that answered differently. Like Details it is private.
	ProbeChanges map[string][2]int `json:"probeChanges,omitempty"`
	Events       []string          `json:"events"`
	// Details holds raw error text, which can name project directories or
	// databases. It stays in state.json and is never printed or logged.
	Details []string `json:"details"`
}

type pointer struct {
	Target string `json:"target"`
	Backup string `json:"backup"`
	Phase  string `json:"phase"`
	Mode   string `json:"mode"`
	From   string `json:"from"`
}

type Options struct {
	Root           string
	DataBackup     string // "copy" (default) or "none"
	NoAutoRollback bool
	Incoming       []string // components an installer is about to add: php8.6, nginx, apache, mysql80, mysql57
	Backup         string   // rollback: explicit backup directory
	RestoreData    bool     // rollback: also restore the cold database copies
	NoLaunch       bool     // do not reopen a panel window afterwards
	Out            io.Writer
}

func (o Options) say(format string, args ...any) {
	if o.Out != nil {
		fmt.Fprintf(o.Out, format+"\n", args...)
	}
}

func (st *State) event(o Options, format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	text = time.Now().Format("15:04:05") + " " + text
	st.Events = append(st.Events, text)
	o.say("%s", text)
}

// private records the raw error in the state file and returns a message that
// is safe for logs and installer output.
func (st *State) private(public string, detail error) error {
	if detail == nil {
		return nil
	}
	st.Details = append(st.Details, time.Now().Format("15:04:05")+" "+public+": "+detail.Error())
	return errors.New(public + " (details: state.json in the migration backup)")
}
func (st *State) save() error {
	st.Updated = time.Now().Format(time.RFC3339)
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return settings.AtomicWrite(filepath.Join(st.Directory, "state.json"), b, 0600)
}
func pointerPath(root string) string { return filepath.Join(root, "config", "migration.json") }
func (st *State) publish(root string) error {
	if err := st.save(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(pointer{st.Target, st.Directory, st.Phase, st.Mode, st.From}, "", "  ")
	if err != nil {
		return err
	}
	return settings.AtomicWrite(pointerPath(root), b, 0600)
}
func readPointer(root string) (pointer, bool) {
	var p pointer
	b, err := os.ReadFile(pointerPath(root))
	if err != nil || json.Unmarshal(b, &p) != nil {
		return p, false
	}
	return p, true
}

// LoadState reads the state of the most recent migration, or of an explicit
// backup directory.
func LoadState(root, backup string) (*State, error) {
	if backup == "" {
		p, ok := readPointer(root)
		if !ok {
			return nil, errors.New("no migration has been recorded for this installation")
		}
		backup = p.Backup
	}
	full, err := filepath.Abs(backup)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(filepath.Join(root, "backups"), full)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return nil, errors.New("migration backup must be inside this installation's backups directory")
	}
	b, err := os.ReadFile(filepath.Join(full, "state.json"))
	if err != nil {
		return nil, err
	}
	st := &State{}
	if err = json.Unmarshal(b, st); err != nil {
		return nil, err
	}
	st.Directory = full
	return st, nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}
func copyFile(source, target string) (fileMark, error) {
	in, err := os.Open(source)
	if err != nil {
		return fileMark{}, err
	}
	defer in.Close()
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return fileMark{}, err
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return fileMark{}, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), in)
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return fileMark{}, err
	}
	if info, e := in.Stat(); e == nil {
		_ = os.Chtimes(target, info.ModTime(), info.ModTime())
	}
	return fileMark{SHA256: hex.EncodeToString(h.Sum(nil)), Size: n}, nil
}

// copyTree copies regular files only. Links are refused rather than followed
// so a backup can never reach outside the directory it describes.
func copyTree(source, target string, marks map[string]fileMark) (dirMark, error) {
	var total dirMark
	err := filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("linked entry is not backed up: %s", rel)
		}
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(target, rel), 0700)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		mark, err := copyFile(path, filepath.Join(target, rel))
		if err != nil {
			return err
		}
		total.Files++
		total.Bytes += mark.Size
		if marks != nil {
			marks[filepath.ToSlash(rel)] = mark
		}
		return nil
	})
	total.Copied = err == nil
	return total, err
}
func measure(dir string) dirMark {
	var m dirMark
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			m.Files++
			m.Bytes += info.Size()
		}
		return nil
	})
	return m
}

var sqliteMagic = []byte("SQLite format 3\x00")

// sqliteFiles finds real SQLite databases (by header, not by name) below the
// directories of projects configured for SQLite.
func sqliteFiles(s *settings.Settings) []string {
	seen, out := map[string]bool{}, []string{}
	for _, site := range s.Sites {
		if site.Database != "sqlite" {
			continue
		}
		// A project directory may itself be a junction or link, which Walk
		// would not enter; walk what it points to.
		// The trailing separator makes the first lookup follow the link.
		start := strings.TrimRight(site.Directory, "/"+string(os.PathSeparator)) + string(os.PathSeparator)
		_ = filepath.Walk(start, func(path string, info os.FileInfo, err error) error {
			path = filepath.Clean(path)
			if err != nil {
				if info != nil && info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if info.IsDir() {
				if settings.OneOf(strings.ToLower(info.Name()), "node_modules", "vendor", ".git", "cache") {
					return filepath.SkipDir
				}
				return nil
			}
			if !settings.OneOf(strings.ToLower(filepath.Ext(path)), ".sqlite", ".sqlite3", ".db", ".db3") || info.Size() < 16 {
				return nil
			}
			key := strings.ToLower(path)
			if seen[key] {
				return nil
			}
			// A candidate that cannot be read (locked by another program) is
			// kept in the list so the backup fails loudly instead of
			// silently leaving a database out.
			head := make([]byte, 16)
			f, e := os.Open(path)
			if e == nil {
				_, e = io.ReadFull(f, head)
				f.Close()
			}
			if e != nil || bytes.Equal(head, sqliteMagic) {
				seen[key] = true
				out = append(out, path)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

type panels struct{ legacy, golang []platform.ProcessInfo }

func panelProcesses(root string) panels {
	var p panels
	for _, proc := range platform.ProcessesUnder(filepath.Join(root, "soft", "panel")) {
		if proc.Pid == os.Getpid() {
			continue
		}
		if strings.EqualFold(filepath.Base(proc.Path), LegacyExe) {
			p.legacy = append(p.legacy, proc)
		} else if strings.EqualFold(filepath.Base(proc.Path), GoExe) {
			p.golang = append(p.golang, proc)
		}
	}
	return p
}

// componentProcesses lists processes that would hold locks on the service
// components of this installation.
func componentProcesses(root string) []platform.ProcessInfo {
	out := []platform.ProcessInfo{}
	for _, dir := range []string{"panel", "php", "nginx", "apache", "mysql", "db-manager", "sftpgo"} {
		for _, proc := range platform.ProcessesUnder(filepath.Join(root, "soft", dir)) {
			if proc.Pid != os.Getpid() {
				out = append(out, proc)
			}
		}
	}
	return out
}
func describe(list []platform.ProcessInfo) string {
	names := []string{}
	for _, p := range list {
		names = append(names, fmt.Sprintf("%s (PID %d)", filepath.Base(p.Path), p.Pid))
	}
	return strings.Join(names, ", ")
}

func mode(root string) (string, string) {
	phase := ""
	if p, ok := readPointer(root); ok {
		phase = p.Phase
	}
	if settings.Exists(filepath.Join(root, "soft", "panel", LegacyExe)) && settings.Exists(filepath.Join(root, "config", "panel.json")) && phase != PhaseCompleted {
		return ModeLegacy, phase
	}
	return ModeUpdate, phase
}

// Inspect inventories an installation without writing to it.
func Inspect(root string, incoming ...string) (*Inventory, error) {
	// An installer adds missing bundled components after preparation, so
	// their absence must not block it.
	arriving := func(name string) bool { return settings.OneOf(name, incoming...) }
	full, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	inv := &Inventory{Root: full, Target: version.Number, PHPUsed: map[string]int{}, Databases: map[string]int{}, DataBytes: map[string]int64{}, PHPInstalled: []string{}, PHPLegacyInUse: []string{}, Running: []string{}, Blockers: []string{}, Warnings: []string{}}
	legacy := filepath.Join(full, "soft", "panel", LegacyExe)
	inv.LegacyPresent = settings.Exists(legacy)
	inv.LegacyVersion = platform.FileVersion(legacy)
	inv.GoPresent = settings.Exists(filepath.Join(full, "soft", "panel", GoExe))
	inv.Mode, inv.MigrationPhase = mode(full)
	inv.FreeBytes = platform.FreeBytes(full)
	s, err := settings.Load(full)
	if err != nil {
		inv.Blockers = append(inv.Blockers, "configuration cannot be loaded by the Go panel: "+err.Error())
		return inv, nil
	}
	if !settings.Exists(s.Path()) {
		inv.Warnings = append(inv.Warnings, "no panel.json: nothing to migrate, the Go panel starts with defaults")
	}
	r := engine.New(s)
	if err = r.Adopt(); err != nil {
		inv.Blockers = append(inv.Blockers, "process ledger cannot be read: "+err.Error())
	}
	inv.SchemaVersion, inv.WebServer, inv.PHPDefault, inv.MySQLActive, inv.Projects = s.SchemaVersion, s.WebServer, s.PHPDefault, s.MySQLActive, len(s.Sites)
	inv.PHPInstalled = r.InstalledPHPVersions()
	root0 := strings.ToLower(full) + `\`
	for _, site := range s.Sites {
		inv.PHPUsed[site.PHP]++
		inv.Databases[site.Database]++
		if site.Enabled {
			inv.ProjectsEnabled++
		}
		if site.HTTPS {
			inv.HTTPSProjects++
		}
		if info, e := os.Lstat(site.Directory); e == nil && !info.IsDir() {
			inv.LinkedDirectories++
		}
		if !strings.HasPrefix(strings.ToLower(filepath.Clean(site.Directory))+`\`, root0) {
			inv.ExternalDirectories++
		}
		// A directory that exists but cannot be reached from this process
		// (for example a junction refused by a process mitigation such as
		// RedirectionGuard) would stop every panel started from here, so it
		// must be found before anything is stopped.
		if _, e := os.Stat(site.Directory); e != nil {
			if os.IsNotExist(e) {
				inv.MissingDirectories++
			} else {
				inv.InaccessibleDirectories++
			}
		}
	}
	if inv.InaccessibleDirectories > 0 {
		inv.Blockers = append(inv.Blockers, fmt.Sprintf("%d project director(ies) exist but cannot be accessed from this process (junction or link refused by a process restriction)", inv.InaccessibleDirectories))
	}
	for branch := range inv.PHPUsed {
		if branch == settings.PHPDisabled {
			continue
		}
		if arriving("php" + branch) {
			continue
		}
		if !settings.Exists(filepath.Join(full, "soft", "php", branch, "php-cgi.exe")) {
			inv.Blockers = append(inv.Blockers, fmt.Sprintf("PHP %s is used by %d project(s) but is not installed", branch, inv.PHPUsed[branch]))
		} else if !settings.OneOf(branch, settings.BundledPHPVersions...) {
			inv.PHPLegacyInUse = append(inv.PHPLegacyInUse, branch)
		}
	}
	sort.Strings(inv.PHPLegacyInUse)
	needed := map[string]bool{}
	for _, site := range s.Sites {
		if site.UsesPHP() && settings.OneOf(site.Database, "mysql57", "mysql80") {
			needed[site.Database] = true
		}
	}
	for _, kind := range []string{"mysql57", "mysql80"} {
		data := filepath.Join(full, "data", kind)
		if settings.Exists(data) {
			inv.DataBytes[kind] = measure(data).Bytes
		}
		if needed[kind] {
			if !arriving(kind) && !settings.Exists(filepath.Join(full, "soft", "mysql", settings.DatabaseVersion(kind), "bin", "mysqld.exe")) {
				inv.Blockers = append(inv.Blockers, "MySQL "+settings.DatabaseVersion(kind)+" is used by projects but is not installed")
			}
			if !settings.Exists(filepath.Join(data, "mysql")) {
				inv.Warnings = append(inv.Warnings, "MySQL "+settings.DatabaseVersion(kind)+" is configured for projects but has no initialized data directory")
			}
		}
	}
	web := filepath.Join(full, "soft", "nginx", "nginx.exe")
	if s.WebServer == "apache" {
		web = filepath.Join(full, "soft", "apache", "2.4.39", "bin", "httpd.exe")
	}
	if inv.Projects > 0 && !arriving(s.WebServer) && !settings.Exists(web) {
		inv.Blockers = append(inv.Blockers, "the configured web server ("+s.WebServer+") is not installed")
	}
	for _, path := range sqliteFiles(s) {
		if info, e := os.Stat(path); e == nil {
			inv.SQLiteFiles++
			inv.SQLiteBytes += info.Size()
		}
	}
	inv.ConfigFiles = measure(filepath.Join(full, "config")).Files
	inv.CertificateFiles = measure(filepath.Join(full, "config", "ssl")).Files
	if entries, e := os.ReadDir(filepath.Join(full, "backups")); e == nil {
		inv.BackupEntries = len(entries)
	}
	for _, p := range r.Processes() {
		inv.Running = append(inv.Running, p.Key)
	}
	running := panelProcesses(full)
	inv.LegacyPanelRunning, inv.GoPanelRunning = len(running.legacy) > 0, len(running.golang) > 0
	owned := map[int]bool{}
	for _, p := range r.Processes() {
		owned[p.Pid] = true
		for _, child := range platform.Children(p.Pid) {
			owned[child] = true
		}
	}
	stray := []platform.ProcessInfo{}
	for _, p := range componentProcesses(full) {
		if !owned[p.Pid] && !owned[platform.ParentPID(p.Pid)] && !strings.EqualFold(filepath.Dir(p.Path), filepath.Join(full, "soft", "panel")) {
			stray = append(stray, p)
		}
	}
	if len(stray) > 0 {
		inv.Blockers = append(inv.Blockers, "component processes outside the panel's ledger hold file locks: "+describe(stray))
	}
	inv.BackupBytesNeeded = measure(filepath.Join(full, "config")).Bytes + inv.SQLiteBytes + inv.DataBytes["mysql57"] + inv.DataBytes["mysql80"] + 128<<20
	if inv.FreeBytes > 0 && inv.FreeBytes < inv.BackupBytesNeeded {
		inv.Warnings = append(inv.Warnings, "not enough free space for a full cold copy of the database directories; free space or choose --data-backup none")
	}
	if inv.Mode == ModeLegacy && inv.LegacyVersion == "" {
		inv.Warnings = append(inv.Warnings, "the legacy executable has no readable version")
	}
	sort.Strings(inv.Blockers)
	return inv, nil
}

// fingerprint summarizes every user table of one MySQL instance as a hash of
// schema.table names and exact row counts. Schemas that cannot be counted in
// time are recorded as skipped so that both sides compare the same set.
func fingerprint(ctx context.Context, r *engine.Runtime, kind string, skip []string) (string, int, []string, error) {
	out, err := r.Query(ctx, kind, "SELECT table_schema, table_name FROM information_schema.tables WHERE table_type='BASE TABLE' AND table_schema NOT IN ('mysql','sys','information_schema','performance_schema') ORDER BY table_schema, table_name;")
	if err != nil {
		return "", 0, nil, errors.New("cannot list tables of " + kind)
	}
	schemas, order, tables := map[string][]string{}, []string{}, 0
	for i, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		parts := strings.SplitN(line, "\t", 2)
		if i == 0 || len(parts) != 2 {
			continue
		}
		if _, ok := schemas[parts[0]]; !ok {
			order = append(order, parts[0])
		}
		schemas[parts[0]] = append(schemas[parts[0]], parts[1])
		tables++
	}
	quote := func(v string) string { return "`" + strings.ReplaceAll(v, "`", "``") + "`" }
	h := sha256.New()
	skipped := []string{}
	for _, schema := range order {
		fmt.Fprintf(h, "schema %s %d\n", schema, len(schemas[schema]))
		if settings.OneOf(schema, skip...) {
			skipped = append(skipped, schema)
			continue
		}
		var sql strings.Builder
		for _, table := range schemas[schema] {
			fmt.Fprintf(&sql, "SELECT COUNT(*) FROM %s.%s;\n", quote(schema), quote(table))
		}
		counts, e := r.Query(ctx, kind, sql.String())
		if e != nil {
			if skip != nil {
				return "", 0, nil, errors.New("a table that was countable before migration can no longer be read in " + kind)
			}
			skipped = append(skipped, schema)
			continue
		}
		io.WriteString(h, strings.ReplaceAll(counts, "\r", ""))
	}
	return hex.EncodeToString(h.Sum(nil)), tables, skipped, nil
}

// probe requests every enabled project through the running web server and
// records only the HTTP status.
func probe(r *engine.Runtime) map[string]int {
	result := map[string]int{}
	var lock sync.Mutex
	var wait sync.WaitGroup
	gate := make(chan struct{}, 4)
	shared := r.SharedPort()
	for _, site := range r.Settings.Sites {
		if !site.Enabled {
			continue
		}
		wait.Add(1)
		go func(site *settings.Site) {
			defer wait.Done()
			gate <- struct{}{}
			defer func() { <-gate }()
			scheme, port := "http", site.HTTPPort
			if site.HTTPS {
				scheme, port = "https", site.HTTPSPort
			} else if shared > 0 {
				port = shared
			}
			// Never record an answer from another installation that
			// happens to listen on the same port.
			if !r.OwnsPort(port) {
				lock.Lock()
				result[site.ID] = -1
				lock.Unlock()
				return
			}
			address := fmt.Sprintf("127.0.0.1:%d", port)
			client := &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{
				DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, network, address)
				},
				TLSClientConfig:   &tls.Config{InsecureSkipVerify: true, ServerName: site.Domain},
				DisableKeepAlives: true,
			}}
			status := -1
			if response, err := client.Get(scheme + "://" + site.Domain + "/"); err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
				response.Body.Close()
				status = response.StatusCode
			}
			lock.Lock()
			result[site.ID] = status
			lock.Unlock()
		}(site)
	}
	wait.Wait()
	return result
}

// compareProbes returns how many projects answered before and how many of
// those now answer with a different status.
func compareProbes(before, after map[string]int) (int, int) {
	answered, changed := 0, 0
	for id, status := range before {
		if status < 0 {
			continue
		}
		answered++
		if after[id] != status {
			changed++
		}
	}
	return answered, changed
}
func verifyProbes(r *engine.Runtime, before map[string]int) (int, int) {
	answered, changed, _ := verifyProbesDetail(r, before)
	return answered, changed
}

// verifyProbesDetail also returns, per project id, the status before and
// after for every project that still differs after the retries.
func verifyProbesDetail(r *engine.Runtime, before map[string]int) (int, int, map[string][2]int) {
	answered, changed := 0, 0
	var after map[string]int
	for attempt := 0; attempt < 4; attempt++ {
		after = probe(r)
		answered, changed = compareProbes(before, after)
		if changed == 0 {
			break
		}
		time.Sleep(3 * time.Second)
	}
	return answered, changed, probeChanges(before, after)
}
func probeChanges(before, after map[string]int) map[string][2]int {
	out := map[string][2]int{}
	for id, status := range before {
		if status >= 0 && after[id] != status {
			out[id] = [2]int{status, after[id]}
		}
	}
	return out
}

// summarizeChanges describes status changes without naming projects, for
// example "403 -> 404 x1".
func summarizeChanges(changes map[string][2]int) string {
	counts := map[string]int{}
	for _, pair := range changes {
		to := fmt.Sprint(pair[1])
		if pair[1] < 0 {
			to = "no answer"
		}
		counts[fmt.Sprintf("%d -> %s", pair[0], to)]++
	}
	parts := []string{}
	for key, n := range counts {
		parts = append(parts, fmt.Sprintf("%s x%d", key, n))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

// compareSettings checks that the Go panel kept every value the old panel
// wrote. Only values the runtime is expected to reassign may differ.
func compareSettings(before, after []byte) []string {
	var a, b map[string]any
	if json.Unmarshal(bytes.TrimPrefix(before, []byte{0xef, 0xbb, 0xbf}), &a) != nil || json.Unmarshal(bytes.TrimPrefix(after, []byte{0xef, 0xbb, 0xbf}), &b) != nil {
		return []string{"panel.json is not readable"}
	}
	differences := []string{}
	volatile := map[string]bool{"phpPools": true, "windowWidth": true, "windowHeight": true, "windowMaximized": true, "sidebarWidth": true, "root": true, "sites": true}
	for key, value := range a {
		if !volatile[key] && !reflect.DeepEqual(value, b[key]) {
			differences = append(differences, key)
		}
	}
	index := func(v any) map[string]map[string]any {
		out := map[string]map[string]any{}
		list, _ := v.([]any)
		for _, item := range list {
			if site, ok := item.(map[string]any); ok {
				id, _ := site["id"].(string)
				out[id] = site
			}
		}
		return out
	}
	old, current := index(a["sites"]), index(b["sites"])
	for id, site := range old {
		next, ok := current[id]
		if !ok {
			differences = append(differences, "sites[]: a project is missing")
			continue
		}
		pinned, _ := site["portPinned"].(bool)
		for key, value := range site {
			if key == "fastCgiPort" || (!pinned && (key == "httpPort" || key == "httpsPort")) {
				continue
			}
			if !reflect.DeepEqual(value, next[key]) {
				differences = append(differences, "sites[]."+key)
			}
		}
	}
	sort.Strings(differences)
	return differences
}

func waitUnlocked(ctx context.Context, root string) error {
	deadline := time.Now().Add(60 * time.Second)
	for {
		left := componentProcesses(root)
		if len(left) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("processes still hold files of this installation: " + describe(left))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// legacyStart asks the old panel to start the environment it used to run.
func legacyStart(ctx context.Context, root string) error {
	exe := filepath.Join(root, "soft", "panel", LegacyExe)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--root", root, "--start")
	platform.Configure(cmd)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the legacy panel could not start the environment: %w", err)
	}
	return nil
}

func isDatabase(key string) bool { return key == "mysql57" || key == "mysql80" }

// Prepare backs up, stops the environment cleanly and records everything
// Finish and Rollback need. It leaves the installation stopped and unlocked.
// If it fails after stopping anything, the previous panel is asked to start
// the environment again.
func Prepare(ctx context.Context, o Options) (*State, error) {
	root, err := filepath.Abs(o.Root)
	if err != nil {
		return nil, err
	}
	if o.DataBackup == "" {
		o.DataBackup = "copy"
	}
	if !settings.OneOf(o.DataBackup, "copy", "none") {
		return nil, errors.New("--data-backup copy|none")
	}
	inv, err := Inspect(root, o.Incoming...)
	if err != nil {
		return nil, err
	}
	if len(inv.Blockers) > 0 {
		return nil, errors.New("migration blocked:\n  " + strings.Join(inv.Blockers, "\n  "))
	}
	if o.DataBackup == "copy" && inv.Mode == ModeLegacy && inv.FreeBytes > 0 && inv.FreeBytes < inv.BackupBytesNeeded {
		return nil, fmt.Errorf("not enough free space for the cold database copy (%d MB needed, %d MB free)", inv.BackupBytesNeeded>>20, inv.FreeBytes>>20)
	}
	s, err := settings.Load(root)
	if err != nil {
		return nil, err
	}
	r := engine.New(s)
	st := &State{Target: version.Number, From: inv.LegacyVersion, Mode: inv.Mode, Phase: PhasePreparing, Created: time.Now().Format(time.RFC3339), DataBackup: o.DataBackup,
		Config: map[string]fileMark{}, Panel: map[string]fileMark{}, SQLite: map[string]fileMark{}, Data: map[string]dirMark{}, MySQL: map[string]string{}, MySQLTables: map[string]int{}, MySQLSkipped: map[string][]string{}, Probes: map[string]int{}, WasRunning: []string{}}
	if st.Mode == ModeUpdate {
		st.From = platform.FileVersion(filepath.Join(root, "soft", "panel", GoExe))
		st.DataBackup = "none"
	}
	st.Directory = filepath.Join(root, "backups", "migration-"+version.Number+"-"+time.Now().Format("20060102-150405"))
	if settings.Exists(st.Directory) {
		return nil, errors.New("a migration backup with this timestamp already exists; retry")
	}
	stopped := false
	err = r.Operation(func() error {
		for _, p := range r.Processes() {
			st.WasRunning = append(st.WasRunning, p.Key)
		}
		running := panelProcesses(root)
		st.LegacyPanelWasRunning, st.GoPanelWasRunning = len(running.legacy) > 0, len(running.golang) > 0
		st.event(o, "Migration %s: %s -> %s, %d project(s), %d service process(es) running", st.Mode, st.From, st.Target, len(r.Settings.Sites), len(st.WasRunning))
		if _, e := copyTree(filepath.Join(root, "config"), filepath.Join(st.Directory, "config"), st.Config); e != nil && !errors.Is(e, os.ErrNotExist) {
			return st.private("the configuration directory cannot be backed up", e)
		}
		if st.Mode == ModeLegacy {
			mark, e := copyFile(filepath.Join(root, "soft", "panel", LegacyExe), filepath.Join(st.Directory, "panel", LegacyExe))
			if e != nil {
				return e
			}
			st.Panel[LegacyExe] = mark
		}
		if ledger := filepath.Join(root, "temp", "panel-processes.json"); settings.Exists(ledger) {
			if _, e := copyFile(ledger, filepath.Join(st.Directory, "temp", "panel-processes.json")); e != nil {
				return e
			}
		}
		if e := st.save(); e != nil {
			return e
		}
		st.event(o, "Configuration backed up: %d file(s), %d certificate file(s)", len(st.Config), inv.CertificateFiles)
		if r.Alive(r.Settings.WebServer) {
			st.Probes = probe(r)
			answered, _ := compareProbes(st.Probes, st.Probes)
			st.event(o, "Recorded HTTP status of %d enabled project(s); %d answered", len(st.Probes), answered)
		}
		// Refuse before stopping anything when a project database is held
		// open exclusively by another program: it could not be backed up.
		if st.Mode == ModeLegacy {
			for i, path := range sqliteFiles(r.Settings) {
				f, e := os.Open(path)
				if e != nil {
					return st.private(fmt.Sprintf("SQLite database #%d is in use by another program and cannot be backed up; nothing was stopped", i+1), e)
				}
				f.Close()
			}
		}
		stopped = true
		if e := r.StopTransfer(ctx); e != nil {
			return st.private("the file transfer service could not be stopped", e)
		}
		running = panelProcesses(root)
		for _, p := range append(running.legacy, running.golang...) {
			if e := platform.Terminate(p); e != nil {
				return fmt.Errorf("cannot close the running panel window: %w", e)
			}
		}
		for _, service := range []string{"web", "php", "dbpage"} {
			if e := r.Service(ctx, service, "stop"); e != nil {
				return st.private("a running service could not be stopped", e)
			}
		}
		if st.Mode == ModeLegacy {
			for _, kind := range []string{"mysql80", "mysql57"} {
				if !r.Alive(kind) {
					continue
				}
				value, tables, skipped, e := fingerprint(ctx, r, kind, nil)
				if e != nil {
					return e
				}
				st.MySQL[kind], st.MySQLTables[kind], st.MySQLSkipped[kind] = value, tables, skipped
				st.event(o, "MySQL %s: %d table(s) counted, %d schema(s) not countable", settings.DatabaseVersion(kind), tables, len(skipped))
			}
		}
		if e := r.Stop(ctx); e != nil {
			return st.private("the environment could not be stopped cleanly", e)
		}
		if e := waitUnlocked(ctx, root); e != nil {
			return e
		}
		st.event(o, "Environment stopped; no component process holds a file lock")
		if st.Mode == ModeLegacy {
			for _, path := range sqliteFiles(r.Settings) {
				name := fmt.Sprintf("%04d-%s", len(st.SQLite), filepath.Base(path))
				mark, e := copyFile(path, filepath.Join(st.Directory, "sqlite", name))
				if e != nil {
					return st.private(fmt.Sprintf("SQLite database #%d cannot be copied; it is in use by another program", len(st.SQLite)+1), e)
				}
				mark.Backup = name
				st.SQLite[path] = mark
				for _, suffix := range []string{"-wal", "-shm", "-journal"} {
					if settings.Exists(path + suffix) {
						if _, e = copyFile(path+suffix, filepath.Join(st.Directory, "sqlite", name+suffix)); e != nil {
							return e
						}
					}
				}
			}
			st.event(o, "SQLite: %d database file(s) copied and hashed", len(st.SQLite))
			for _, kind := range []string{"mysql57", "mysql80"} {
				data := filepath.Join(root, "data", kind)
				if !settings.Exists(data) {
					continue
				}
				mark := measure(data)
				if st.DataBackup == "copy" {
					copied, e := copyTree(data, filepath.Join(st.Directory, "data", kind), nil)
					if e != nil {
						return st.private("the MySQL "+settings.DatabaseVersion(kind)+" data directory cannot be copied completely", e)
					}
					if copied.Files != mark.Files || copied.Bytes != mark.Bytes {
						return errors.New("cold copy of " + kind + " does not match its source")
					}
					mark.Copied = true
				}
				st.Data[kind] = mark
				st.event(o, "MySQL %s data: %d file(s), %d MB, cold copy=%v", settings.DatabaseVersion(kind), mark.Files, mark.Bytes>>20, mark.Copied)
			}
		}
		st.Phase = PhasePrepared
		return st.publish(root)
	})
	if err != nil {
		st.event(o, "Preparation failed: %v", err)
		if stopped {
			if e := restart(ctx, o, root, st); e != nil {
				st.event(o, "The previous environment could not be restarted automatically: %v", e)
			} else {
				st.event(o, "The previous environment was started again; nothing was migrated")
			}
		}
		if settings.Exists(st.Directory) {
			_ = st.save()
		}
		return st, err
	}
	return st, nil
}

func (st *State) wasTransferRunning() bool {
	return slices.Contains(st.WasRunning, engine.TransferService)
}

func (st *State) wasProjectEnvironmentRunning() bool {
	for _, key := range st.WasRunning {
		if key == "nginx" || key == "apache" || isDatabase(key) || strings.HasPrefix(key, "php-") {
			return true
		}
	}
	return false
}

// restart returns the environment to whichever panel ran it before Prepare.
func restart(ctx context.Context, o Options, root string, st *State) error {
	if len(st.WasRunning) > 0 {
		if st.Mode == ModeLegacy {
			if err := legacyStart(ctx, root); err != nil {
				return err
			}
		} else {
			s, err := settings.Load(root)
			if err != nil {
				return err
			}
			r := engine.New(s)
			if err = r.Operation(func() error {
				if st.wasTransferRunning() {
					if err := r.Service(ctx, engine.TransferService, "start"); err != nil {
						return err
					}
				}
				if st.wasProjectEnvironmentRunning() {
					return r.Start(ctx)
				}
				return nil
			}); err != nil {
				return err
			}
		}
	}
	if o.NoLaunch {
		return nil
	}
	if st.Mode == ModeLegacy && st.LegacyPanelWasRunning {
		return platform.StartDetached(filepath.Join(root, "soft", "panel", LegacyExe))
	}
	return nil
}

func (st *State) verifyStatic(root string) error {
	if st.Mode != ModeLegacy {
		return nil
	}
	if mark, ok := st.Config["panel.json"]; ok {
		if hash, _, err := hashFile(filepath.Join(root, "config", "panel.json")); err != nil || hash != mark.SHA256 {
			return errors.New("panel.json changed between backup and hand-over")
		}
	}
	for name, mark := range st.Config {
		if strings.HasPrefix(name, "ssl/") {
			if hash, _, err := hashFile(filepath.Join(root, "config", filepath.FromSlash(name))); err != nil || hash != mark.SHA256 {
				return errors.New("a certificate file changed during migration: " + filepath.Base(name))
			}
		}
	}
	if hash, _, err := hashFile(filepath.Join(root, "soft", "panel", LegacyExe)); err != nil || hash != st.Panel[LegacyExe].SHA256 {
		return errors.New("the legacy executable needed for rollback is missing or changed")
	}
	for path, mark := range st.SQLite {
		if hash, _, err := hashFile(path); err != nil || hash != mark.SHA256 {
			return errors.New("a SQLite database changed while the environment was stopped")
		}
	}
	for kind, mark := range st.Data {
		if now := measure(filepath.Join(root, "data", kind)); now.Files != mark.Files || now.Bytes != mark.Bytes {
			return errors.New("the " + kind + " data directory changed while the environment was stopped")
		}
	}
	for _, branch := range phpBranches(st, root) {
		if !settings.Exists(filepath.Join(root, "soft", "php", branch, "php-cgi.exe")) {
			return errors.New("PHP " + branch + " used by existing projects is no longer installed")
		}
	}
	return nil
}
func phpBranches(st *State, root string) []string {
	out := []string{}
	b, err := os.ReadFile(filepath.Join(st.Directory, "config", "panel.json"))
	if err != nil {
		return out
	}
	var old struct {
		Sites []struct {
			PHP string `json:"php"`
		} `json:"sites"`
	}
	if json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &old) != nil {
		return out
	}
	seen := map[string]bool{}
	for _, site := range old.Sites {
		if site.PHP != "" && site.PHP != settings.PHPDisabled && !seen[site.PHP] {
			seen[site.PHP] = true
			out = append(out, site.PHP)
		}
	}
	return out
}

// Finish starts the prepared installation under the Go engine and verifies
// it against the recorded state. A failed verification rolls back.
func Finish(ctx context.Context, o Options) (*State, error) {
	root, err := filepath.Abs(o.Root)
	if err != nil {
		return nil, err
	}
	st, err := LoadState(root, "")
	if err != nil {
		return nil, err
	}
	if st.Phase != PhasePrepared {
		return st, fmt.Errorf("migration is %q, not prepared", st.Phase)
	}
	err = func() error {
		if e := st.verifyStatic(root); e != nil {
			return e
		}
		if st.Mode == ModeLegacy {
			st.event(o, "Verified in place: panel.json, %d certificate/config file(s), %d SQLite file(s), %d MySQL data director(ies), legacy PHP branches", len(st.Config), len(st.SQLite), len(st.Data))
		}
		s, e := settings.Load(root)
		if e != nil {
			return e
		}
		r := engine.New(s)
		return r.Operation(func() error {
			if len(st.WasRunning) == 0 {
				st.event(o, "The environment was stopped before the migration and stays stopped")
				return nil
			}
			for _, kind := range []string{"mysql80", "mysql57"} {
				before, ok := st.MySQL[kind]
				if !ok {
					continue
				}
				if e := r.Service(ctx, kind, "start"); e != nil {
					return st.private("MySQL "+settings.DatabaseVersion(kind)+" could not be started by the Go panel", e)
				}
				skip := st.MySQLSkipped[kind]
				if skip == nil {
					skip = []string{}
				}
				after, tables, _, e := fingerprint(ctx, r, kind, skip)
				if e != nil {
					return e
				}
				if after != before || tables != st.MySQLTables[kind] {
					return errors.New("MySQL " + settings.DatabaseVersion(kind) + " tables or row counts differ after the hand-over")
				}
				st.event(o, "MySQL %s: %d table(s), names and row counts identical", settings.DatabaseVersion(kind), tables)
			}
			if st.wasProjectEnvironmentRunning() {
				if e := r.Start(ctx); e != nil {
					return st.private("the environment could not be started by the Go panel", e)
				}
			}
			if st.wasTransferRunning() {
				if e := r.Service(ctx, engine.TransferService, "start"); e != nil {
					return st.private("the file transfer service could not be started by the Go panel", e)
				}
				st.event(o, "File transfer service restarted with its existing accounts")
			}
			st.event(o, "Environment started by the Go panel: %d service process(es)", len(r.Processes()))
			for _, key := range st.WasRunning {
				if (isDatabase(key) || key == "nginx" || key == "apache") && !r.Alive(key) {
					return errors.New(key + " ran before the migration but is not running now")
				}
			}
			if len(st.Probes) > 0 {
				answered, changed, changes := verifyProbesDetail(r, st.Probes)
				if changed > 0 {
					st.ProbeChanges = changes
					return fmt.Errorf("%d of %d project(s) answer with a different HTTP status than before (%s; project ids are in state.json of the backup)", changed, answered, summarizeChanges(changes))
				}
				st.event(o, "HTTP: %d project(s) answer with the same status as before", answered)
			}
			if st.Mode == ModeLegacy {
				before, e := os.ReadFile(filepath.Join(st.Directory, "config", "panel.json"))
				if e != nil {
					return e
				}
				after, e := os.ReadFile(r.Settings.Path())
				if e != nil {
					return e
				}
				if differences := compareSettings(before, after); len(differences) > 0 {
					return errors.New("settings changed during the hand-over: " + strings.Join(differences, ", "))
				}
				st.event(o, "Settings: every project and panel value preserved")
			}
			return nil
		})
	}()
	if err != nil {
		st.event(o, "Verification failed: %v", err)
		_ = st.save()
		if st.Mode == ModeLegacy && !o.NoAutoRollback {
			if _, e := Rollback(ctx, o); e != nil {
				return st, fmt.Errorf("%w; automatic rollback also failed: %v", err, e)
			}
			return st, fmt.Errorf("%w; rolled back to the legacy panel", err)
		}
		return st, err
	}
	st.Phase = PhaseCompleted
	st.event(o, "Migration to %s completed; backup kept at backups/%s", st.Target, filepath.Base(st.Directory))
	if err = st.publish(root); err != nil {
		return st, err
	}
	if panel := filepath.Join(root, "soft", "panel", GoExe); !o.NoLaunch && settings.Exists(panel) {
		if st.Mode == ModeLegacy {
			// Existing shortcuts to the old executable now open this panel.
			repointShortcuts(root, panel)
		}
		if st.LegacyPanelWasRunning || st.GoPanelWasRunning {
			_ = platform.StartDetached(panel)
		}
	}
	return st, nil
}

// Rollback hands the installation back to the legacy executable. The current
// configuration is kept beside the backup before the recorded one returns.
func Rollback(ctx context.Context, o Options) (*State, error) {
	root, err := filepath.Abs(o.Root)
	if err != nil {
		return nil, err
	}
	st, err := LoadState(root, o.Backup)
	if err != nil {
		return nil, err
	}
	if st.Mode != ModeLegacy {
		return st, errors.New("this backup is an update between Go versions; there is no legacy panel to return to")
	}
	if !settings.OneOf(st.Phase, PhasePrepared, PhaseCompleted) {
		return st, fmt.Errorf("migration is %q; nothing to roll back", st.Phase)
	}
	legacy := filepath.Join(root, "soft", "panel", LegacyExe)
	if hash, _, e := hashFile(legacy); e != nil || hash != st.Panel[LegacyExe].SHA256 {
		if _, e = copyFile(filepath.Join(st.Directory, "panel", LegacyExe), legacy); e != nil {
			return st, fmt.Errorf("cannot restore the legacy executable: %w", e)
		}
		st.event(o, "Legacy executable restored from the backup")
	}
	s, err := settings.Load(root)
	if err != nil {
		// A damaged current configuration must not prevent returning to the
		// recorded one; stopping then relies on the ledger alone.
		s = settings.Defaults(root)
	}
	r := engine.New(s)
	keep := filepath.Join(st.Directory, "rollback-"+time.Now().Format("20060102-150405"))
	lock, err := platform.Lock(root)
	if err != nil {
		return st, err
	}
	err = func() error {
		defer lock()
		if e := r.Adopt(); e != nil {
			return e
		}
		for _, p := range panelProcesses(root).golang {
			if e := platform.Terminate(p); e != nil {
				return e
			}
		}
		if e := r.Stop(ctx); e != nil {
			return st.private("the Go panel's services could not be stopped", e)
		}
		if e := waitUnlocked(ctx, root); e != nil {
			return e
		}
		st.event(o, "Go panel and its services stopped")
		if _, e := copyTree(filepath.Join(root, "config"), filepath.Join(keep, "config"), nil); e != nil {
			return e
		}
		restored := 0
		for name, mark := range st.Config {
			target := filepath.Join(root, "config", filepath.FromSlash(name))
			if hash, _, e := hashFile(target); e == nil && hash == mark.SHA256 {
				continue
			}
			if _, e := copyFile(filepath.Join(st.Directory, "config", filepath.FromSlash(name)), target); e != nil {
				return e
			}
			restored++
		}
		// Files that did not exist when the backup was taken (for example a
		// custom configuration written under the Go panel) are removed, so
		// the old panel starts from exactly the recorded configuration. They
		// remain available in the copy made above.
		removed := 0
		_ = filepath.Walk(filepath.Join(root, "config"), func(path string, info os.FileInfo, err error) error {
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			rel, e := filepath.Rel(filepath.Join(root, "config"), path)
			if e != nil {
				return nil
			}
			if _, recorded := st.Config[filepath.ToSlash(rel)]; !recorded && path != pointerPath(root) {
				if os.Remove(path) == nil {
					removed++
				}
			}
			return nil
		})
		st.event(o, "Configuration returned to the recorded state: %d file(s) restored, %d newer file(s) removed, current files kept in %s", restored, removed, filepath.Base(keep))
		if o.RestoreData {
			for kind, mark := range st.Data {
				if !mark.Copied {
					continue
				}
				data := filepath.Join(root, "data", kind)
				if e := os.MkdirAll(filepath.Join(keep, "data"), 0700); e != nil {
					return e
				}
				if e := os.Rename(data, filepath.Join(keep, "data", kind)); e != nil {
					return e
				}
				copied, e := copyTree(filepath.Join(st.Directory, "data", kind), data, nil)
				if e != nil {
					return e
				}
				if copied.Files != mark.Files || copied.Bytes != mark.Bytes {
					return errors.New("restored " + kind + " data does not match the cold copy")
				}
			}
			for path, mark := range st.SQLite {
				if hash, _, e := hashFile(path); e == nil && hash == mark.SHA256 {
					continue
				}
				if settings.Exists(path) {
					if _, e := copyFile(path, filepath.Join(keep, "sqlite", mark.Backup)); e != nil {
						return e
					}
				}
				for _, suffix := range []string{"-wal", "-shm", "-journal"} {
					_ = os.Remove(path + suffix)
					if source := filepath.Join(st.Directory, "sqlite", mark.Backup+suffix); settings.Exists(source) {
						if _, e := copyFile(source, path+suffix); e != nil {
							return e
						}
					}
				}
				if _, e := copyFile(filepath.Join(st.Directory, "sqlite", mark.Backup), path); e != nil {
					return e
				}
			}
			st.event(o, "Database files restored from the cold copy; the replaced files are kept in %s", filepath.Base(keep))
		}
		return nil
	}()
	if err != nil {
		st.event(o, "Rollback failed: %v", err)
		_ = st.save()
		return st, err
	}
	st.Phase = PhaseRolledBack
	if err = st.publish(root); err != nil {
		return st, err
	}
	// Shortcuts go back first, so the old panel is reachable even if its
	// environment needs attention before it starts.
	if !o.NoLaunch {
		repointShortcuts(root, legacy)
	}
	if len(st.WasRunning) > 0 {
		if err = legacyStart(ctx, root); err != nil {
			st.event(o, "%v", err)
			_ = st.save()
			return st, err
		}
		st.event(o, "Environment started by the legacy panel %s", st.From)
		if len(st.Probes) > 0 {
			if s, err = settings.Load(root); err == nil {
				r = engine.New(s)
				if err = r.Adopt(); err == nil {
					answered, changed := verifyProbes(r, st.Probes)
					st.event(o, "HTTP after rollback: %d project(s) checked, %d differ from the recorded status", answered, changed)
					if changed > 0 {
						_ = st.save()
						return st, errors.New("rollback finished but some projects answer differently than before the migration")
					}
				}
			}
		}
	}
	if !o.NoLaunch && st.LegacyPanelWasRunning {
		_ = platform.StartDetached(legacy)
	}
	st.event(o, "Rolled back to the legacy panel %s", st.From)
	return st, st.save()
}

// Shutdown stops the environment and closes panel windows of either
// generation that run from this installation. The uninstaller uses it.
func Shutdown(ctx context.Context, root string) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	s, err := settings.Load(root)
	if err != nil {
		s = settings.Defaults(root)
	}
	r := engine.New(s)
	lock, err := platform.Lock(root)
	if err != nil {
		return err
	}
	defer lock()
	if err = r.Adopt(); err != nil {
		return err
	}
	if err = r.StopTransfer(ctx); err != nil {
		return err
	}
	running := panelProcesses(root)
	for _, p := range append(running.legacy, running.golang...) {
		if err = platform.Terminate(p); err != nil {
			return err
		}
	}
	if err = r.Stop(ctx); err != nil {
		return err
	}
	return waitUnlocked(ctx, root)
}

// repointShortcuts retargets shortcuts in the Start menu, on the desktop and
// in the installation directory. Only shortcuts that already point into this
// installation's panel directory are touched; their arguments are kept.
func repointShortcuts(root, target string) {
	const script = `$ErrorActionPreference='SilentlyContinue'
$shell=New-Object -ComObject WScript.Shell
$prefix=(Join-Path $env:YIKAI_ROOT 'soft\panel')+'\'
$folders=@([Environment]::GetFolderPath('Programs'),[Environment]::GetFolderPath('Desktop'),[Environment]::GetFolderPath('CommonPrograms'),[Environment]::GetFolderPath('CommonDesktopDirectory'))
$links=@(Get-ChildItem -LiteralPath $env:YIKAI_ROOT -Filter *.lnk)
foreach($folder in $folders){ if($folder){ $links+=@(Get-ChildItem -LiteralPath $folder -Filter *.lnk -Recurse -Depth 1) } }
foreach($item in $links){ $item | ForEach-Object {
  $link=$shell.CreateShortcut($_.FullName)
  if($link.TargetPath.StartsWith($prefix,[StringComparison]::OrdinalIgnoreCase) -and $link.TargetPath -ne $env:YIKAI_TARGET){ $link.TargetPath=$env:YIKAI_TARGET; $link.IconLocation=$env:YIKAI_TARGET+',0'; $link.Save() }
 }
}`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	platform.Configure(cmd)
	cmd.Env = append(os.Environ(), "YIKAI_ROOT="+root, "YIKAI_TARGET="+target)
	_ = cmd.Run()
}
