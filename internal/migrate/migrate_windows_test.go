//go:build windows

package migrate

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

// legacyRoot builds a stopped installation shaped like the .NET panel's.
func legacyRoot(t *testing.T, php string) (string, *settings.Settings) {
	t.Helper()
	root := t.TempDir()
	for _, branch := range []string{"8.0", "8.2", "8.5"} {
		write(t, filepath.Join(root, "soft", "php", branch, "php-cgi.exe"), "stub")
	}
	write(t, filepath.Join(root, "soft", "panel", LegacyExe), "legacy panel")
	write(t, filepath.Join(root, "soft", "nginx", "nginx.exe"), "stub")
	write(t, filepath.Join(root, "soft", "mysql", "8.0", "bin", "mysqld.exe"), "stub")
	write(t, filepath.Join(root, "config", "ssl", "local.crt"), "certificate")
	write(t, filepath.Join(root, "config", "ssl", "local.key"), "key")
	write(t, filepath.Join(root, "config", "custom-nginx.conf"), "# custom")
	write(t, filepath.Join(root, "data", "mysql80", "mysql", "user.MYD"), "rows")
	write(t, filepath.Join(root, "data", "mysql80", "ibdata1"), strings.Repeat("d", 4096))
	site := filepath.Join(root, "wwwroot", "alpha")
	write(t, filepath.Join(site, "storage", "site.sqlite"), string(sqliteMagic)+"payload")
	write(t, filepath.Join(site, "storage", "notes.db"), "not a database")
	s := settings.Defaults(root)
	s.PHPDefault = "8.2"
	s.Extra = map[string]json.RawMessage{"fileName": json.RawMessage(`"panel.json"`)}
	s.Sites = []*settings.Site{
		{ID: "alpha", Domain: "alpha.localhost", Directory: site, PHP: php, Database: "sqlite", Enabled: true, HTTPPort: 18081, FastCGIPort: 19081, Template: "php", CertificateSource: "auto"},
		{ID: "beta", Domain: "beta.localhost", Directory: filepath.Join(root, "wwwroot", "beta"), PHP: "8.2", Database: "mysql80", DatabaseName: "beta", Enabled: true, HTTPPort: 18082, FastCGIPort: 19082, Template: "php", CertificateSource: "auto"},
	}
	write(t, filepath.Join(root, "wwwroot", "beta", "index.php"), "<?php")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	return root, s
}

func TestInspectLegacyInstallation(t *testing.T) {
	root, _ := legacyRoot(t, "8.0")
	before, _ := os.ReadFile(filepath.Join(root, "config", "panel.json"))
	inv, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Mode != ModeLegacy || !inv.LegacyPresent || inv.GoPresent || len(inv.Blockers) != 0 {
		t.Fatalf("unexpected inventory: %+v", inv)
	}
	if inv.Projects != 2 || inv.PHPUsed["8.0"] != 1 || inv.PHPUsed["8.2"] != 1 || inv.Databases["sqlite"] != 1 || inv.SQLiteFiles != 1 || inv.CertificateFiles != 2 {
		t.Fatalf("wrong counts: %+v", inv)
	}
	if strings.Join(inv.PHPLegacyInUse, ",") != "8.0,8.2" || inv.PHPDefault != "8.2" {
		t.Fatalf("legacy PHP branches not recognized: %v default %s", inv.PHPLegacyInUse, inv.PHPDefault)
	}
	after, _ := os.ReadFile(filepath.Join(root, "config", "panel.json"))
	if string(before) != string(after) || settings.Exists(pointerPath(root)) || settings.Exists(filepath.Join(root, "backups")) {
		t.Fatal("inventory wrote to the installation")
	}
	b, _ := json.Marshal(inv)
	for _, secret := range []string{"123456", "admin888", "alpha.localhost", "beta"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("inventory leaks %q", secret)
		}
	}
}

func TestInspectBlocksMissingPHPBranch(t *testing.T) {
	root, _ := legacyRoot(t, "8.0")
	if err := os.RemoveAll(filepath.Join(root, "soft", "php", "8.0")); err != nil {
		t.Fatal(err)
	}
	inv, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Blockers) != 1 || !strings.Contains(inv.Blockers[0], "PHP 8.0") {
		t.Fatalf("missing branch not blocked: %v", inv.Blockers)
	}
	if _, err = Prepare(context.Background(), Options{Root: root, NoLaunch: true}); err == nil || settings.Exists(filepath.Join(root, "backups")) {
		t.Fatal("blocked migration must not start or write")
	}
}

// A stopped installation exercises backup, in-place verification, completion
// and rollback without any service process.
func TestStoppedMigrationAndRollback(t *testing.T) {
	root, _ := legacyRoot(t, "8.0")
	original, _ := os.ReadFile(filepath.Join(root, "config", "panel.json"))
	ctx := context.Background()
	st, err := Prepare(ctx, Options{Root: root, NoLaunch: true})
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != PhasePrepared || st.Mode != ModeLegacy || len(st.SQLite) != 1 || !st.Data["mysql80"].Copied || st.Data["mysql80"].Files != 2 {
		t.Fatalf("unexpected prepared state: %+v", st)
	}
	for _, name := range []string{"config/panel.json", "config/ssl/local.key", "panel/" + LegacyExe, "data/mysql80/ibdata1", "sqlite/0000-site.sqlite", "state.json"} {
		if !settings.Exists(filepath.Join(st.Directory, filepath.FromSlash(name))) {
			t.Fatalf("backup lacks %s", name)
		}
	}
	state, _ := os.ReadFile(filepath.Join(st.Directory, "state.json"))
	for _, secret := range []string{"123456", "admin888"} {
		if strings.Contains(string(state), secret) {
			t.Fatal("state file contains a credential")
		}
	}
	if st, err = Finish(ctx, Options{Root: root, NoLaunch: true}); err != nil || st.Phase != PhaseCompleted {
		t.Fatal(st, err)
	}
	if now, _ := os.ReadFile(filepath.Join(root, "config", "panel.json")); string(now) != string(original) {
		t.Fatal("a stopped migration must not rewrite panel.json")
	}
	if m, _ := mode(root); m != ModeUpdate {
		t.Fatal("completed migration must not be migrated again")
	}
	// The Go panel later changes settings; rollback returns the recorded ones.
	s, _ := settings.Load(root)
	s.PHPDefault = "8.5"
	s.Sites = s.Sites[:1]
	if err = s.Save(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "config", "custom-nginx.conf"), "# changed by go")
	write(t, filepath.Join(root, "config", "custom-mysql80.ini"), "created after the migration")
	write(t, filepath.Join(root, "wwwroot", "alpha", "storage", "site.sqlite"), string(sqliteMagic)+"changed")
	if err = os.Remove(filepath.Join(root, "soft", "panel", LegacyExe)); err != nil {
		t.Fatal(err)
	}
	if st, err = Rollback(ctx, Options{Root: root, NoLaunch: true, RestoreData: true}); err != nil || st.Phase != PhaseRolledBack {
		t.Fatal(st, err)
	}
	if now, _ := os.ReadFile(filepath.Join(root, "config", "panel.json")); string(now) != string(original) {
		t.Fatal("rollback did not restore panel.json")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "config", "custom-nginx.conf")); string(b) != "# custom" {
		t.Fatal("rollback did not restore custom configuration")
	}
	if settings.Exists(filepath.Join(root, "config", "custom-mysql80.ini")) {
		t.Fatal("rollback left a configuration file that did not exist before the migration")
	}
	if created, _ := filepath.Glob(filepath.Join(st.Directory, "rollback-*", "config", "custom-mysql80.ini")); len(created) != 1 {
		t.Fatal("a removed newer configuration file must be kept in the rollback copy")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "wwwroot", "alpha", "storage", "site.sqlite")); string(b) != string(sqliteMagic)+"payload" {
		t.Fatal("rollback did not restore the SQLite database")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "soft", "panel", LegacyExe)); string(b) != "legacy panel" {
		t.Fatal("rollback did not restore the legacy executable")
	}
	kept, _ := filepath.Glob(filepath.Join(st.Directory, "rollback-*", "config", "panel.json"))
	if len(kept) != 1 {
		t.Fatal("rollback must keep the configuration it replaced")
	}
	if m, _ := mode(root); m != ModeLegacy {
		t.Fatal("a rolled-back installation can be migrated again")
	}
	if _, err = Rollback(ctx, Options{Root: root, NoLaunch: true}); err == nil {
		t.Fatal("second rollback must be refused")
	}
}

func TestFinishDetectsChangedData(t *testing.T) {
	for name, damage := range map[string]func(root string){
		"sqlite": func(root string) {
			_ = os.WriteFile(filepath.Join(root, "wwwroot", "alpha", "storage", "site.sqlite"), append(sqliteMagic, 'x'), 0600)
		},
		"mysql": func(root string) { _ = os.Remove(filepath.Join(root, "data", "mysql80", "ibdata1")) },
		"certificate": func(root string) {
			_ = os.WriteFile(filepath.Join(root, "config", "ssl", "local.key"), []byte("other"), 0600)
		},
		"php branch": func(root string) { _ = os.RemoveAll(filepath.Join(root, "soft", "php", "8.0")) },
		"settings":   func(root string) { _ = os.WriteFile(filepath.Join(root, "config", "panel.json"), []byte("{}"), 0600) },
	} {
		t.Run(name, func(t *testing.T) {
			root, _ := legacyRoot(t, "8.0")
			ctx := context.Background()
			if _, err := Prepare(ctx, Options{Root: root, NoLaunch: true, DataBackup: "none"}); err != nil {
				t.Fatal(err)
			}
			damage(root)
			st, err := Finish(ctx, Options{Root: root, NoLaunch: true, NoAutoRollback: true})
			if err == nil || st.Phase == PhaseCompleted {
				t.Fatal("changed data was not detected")
			}
		})
	}
}

func TestCompareSettings(t *testing.T) {
	before := []byte(`{"webServer":"apache","mysqlPassword":"x","phpPools":{"a":[1]},"fileName":"panel.json","sites":[{"id":"a","php":"8.2","httpPort":81,"fastCgiPort":9001,"portPinned":false,"custom":1},{"id":"b","php":"8.0","httpPort":82,"portPinned":true}]}`)
	same := []byte(`{"webServer":"apache","mysqlPassword":"x","phpPools":{"a":[2]},"fileName":"panel.json","added":true,"sites":[{"id":"b","php":"8.0","httpPort":82,"portPinned":true},{"id":"a","php":"8.2","httpPort":90,"fastCgiPort":9100,"portPinned":false,"custom":1}]}`)
	if d := compareSettings(before, same); len(d) != 0 {
		t.Fatal(d)
	}
	changed := []byte(`{"webServer":"nginx","mysqlPassword":"y","phpPools":{},"sites":[{"id":"a","php":"8.6","httpPort":81,"fastCgiPort":9001,"portPinned":false},{"id":"b","php":"8.0","httpPort":83,"portPinned":true}]}`)
	d := strings.Join(compareSettings(before, changed), ";")
	for _, want := range []string{"webServer", "mysqlPassword", "fileName", "sites[].php", "sites[].custom", "sites[].httpPort"} {
		if !strings.Contains(d, want) {
			t.Fatalf("%s not reported in %s", want, d)
		}
	}
	if strings.Contains(d, "x") && strings.Contains(d, "\"") {
		t.Fatal("differences must name fields, not values")
	}
}

func TestCompareProbes(t *testing.T) {
	answered, changed := compareProbes(map[string]int{"a": 200, "b": 302, "c": -1, "d": 500}, map[string]int{"a": 200, "b": 500, "c": 200, "d": 500})
	if answered != 3 || changed != 1 {
		t.Fatal(answered, changed)
	}
}

func TestLoadStateRefusesOutsideBackups(t *testing.T) {
	root, _ := legacyRoot(t, "8.2")
	outside := t.TempDir()
	write(t, filepath.Join(outside, "state.json"), `{"mode":"legacy","phase":"completed"}`)
	if _, err := LoadState(root, outside); err == nil {
		t.Fatal("a backup outside the installation was accepted")
	}
}

// An installer adds bundled components after preparation; their absence must
// not block it, while branches it does not ship still do.
func TestIncomingComponentsDoNotBlock(t *testing.T) {
	root, _ := legacyRoot(t, "8.5")
	for _, dir := range []string{filepath.Join("soft", "php", "8.5"), filepath.Join("soft", "php", "8.2"), filepath.Join("soft", "nginx"), filepath.Join("soft", "mysql")} {
		if err := os.RemoveAll(filepath.Join(root, dir)); err != nil {
			t.Fatal(err)
		}
	}
	inv, err := Inspect(root, "php8.5", "nginx", "mysql80")
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Blockers) != 1 || !strings.Contains(inv.Blockers[0], "PHP 8.2") {
		t.Fatalf("only the branch that is not arriving may block: %v", inv.Blockers)
	}
}

// Replacing one Go panel with another keeps the installation a Go panel and
// never offers a rollback to an executable that is not there.
func TestUpdateBetweenGoVersions(t *testing.T) {
	root, _ := legacyRoot(t, "8.2")
	if err := os.Remove(filepath.Join(root, "soft", "panel", LegacyExe)); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "soft", "panel", GoExe), "go panel")
	ctx := context.Background()
	st, err := Prepare(ctx, Options{Root: root, NoLaunch: true})
	if err != nil || st.Mode != ModeUpdate || len(st.Data) != 0 || len(st.SQLite) != 0 {
		t.Fatal(st, err)
	}
	if !settings.Exists(filepath.Join(st.Directory, "config", "panel.json")) || settings.Exists(filepath.Join(st.Directory, "data")) {
		t.Fatal("an update backs up configuration only")
	}
	if st, err = Finish(ctx, Options{Root: root, NoLaunch: true}); err != nil || st.Phase != PhaseCompleted {
		t.Fatal(st, err)
	}
	if _, err = Rollback(ctx, Options{Root: root, NoLaunch: true}); err == nil {
		t.Fatal("an update between Go versions has no legacy panel to roll back to")
	}
}

// A project directory can be a junction to a folder elsewhere. Its SQLite
// database must still be found and backed up.
func TestJunctionProjectDatabaseIsBackedUp(t *testing.T) {
	root, s := legacyRoot(t, "8.2")
	real := filepath.Join(t.TempDir(), "real", "linked.localhost")
	write(t, filepath.Join(real, "storage", "linked.sqlite"), string(sqliteMagic)+"behind junction")
	link := filepath.Join(t.TempDir(), "linked.localhost")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, real).CombinedOutput(); err != nil {
		t.Skipf("cannot create a junction here: %v %s", err, out)
	}
	s.Sites = append(s.Sites, &settings.Site{ID: "linked", Domain: "linked.localhost", Directory: link, PHP: "8.2", Database: "sqlite", Enabled: true, HTTPPort: 18083, FastCGIPort: 19083, Template: "php", CertificateSource: "auto"})
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	inv, err := Inspect(root)
	if err != nil || inv.SQLiteFiles != 2 || inv.LinkedDirectories != 1 || inv.ExternalDirectories != 1 || len(inv.Blockers) != 0 {
		t.Fatalf("junction project not inventoried: %+v %v", inv, err)
	}
	st, err := Prepare(context.Background(), Options{Root: root, NoLaunch: true, DataBackup: "none"})
	if err != nil || len(st.SQLite) != 2 {
		t.Fatal(st, err)
	}
}

func TestProbeChangesAreSummarizedWithoutProjectNames(t *testing.T) {
	before := map[string]int{"shop_localhost": 403, "blog_localhost": 200, "down_localhost": -1, "api_localhost": 200, "old_localhost": 403}
	after := map[string]int{"shop_localhost": 404, "blog_localhost": 200, "down_localhost": 200, "api_localhost": -1, "old_localhost": 404}
	changes := probeChanges(before, after)
	if len(changes) != 3 || changes["shop_localhost"] != [2]int{403, 404} || changes["api_localhost"] != [2]int{200, -1} {
		t.Fatal(changes)
	}
	summary := summarizeChanges(changes)
	if summary != "200 -> no answer x1, 403 -> 404 x2" {
		t.Fatal(summary)
	}
	for id := range before {
		if strings.Contains(summary, id) {
			t.Fatal("summary names a project")
		}
	}
}
