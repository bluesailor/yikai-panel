package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyDefaultsAndUnknownRoundTrip(t *testing.T) {
	root := t.TempDir()
	s := Defaults(root)
	site := &Site{ID: "demo", Domain: "demo.localhost", Directory: filepath.Join(root, "wwwroot", "demo"), PHP: "8.2", Template: "php", Database: "sqlite", HTTPPort: 8081}
	s.Sites = append(s.Sites, site)
	s.Extra = map[string]json.RawMessage{"futureSetting": json.RawMessage(`{"a":1}`)}
	site.Extra = map[string]json.RawMessage{"futureSite": json.RawMessage(`"kept"`)}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if string(loaded.Extra["futureSetting"]) != `{"a":1}` && string(loaded.Extra["futureSetting"]) != "{\n      \"a\": 1\n    }" {
		var v map[string]int
		if e := json.Unmarshal(loaded.Extra["futureSetting"], &v); e != nil || v["a"] != 1 {
			t.Fatal("unknown setting lost")
		}
	}
	if string(loaded.Sites[0].Extra["futureSite"]) != `"kept"` {
		t.Fatal("unknown site setting lost")
	}
	if loaded.PHPPoolSize != 4 || loaded.SharedHTTPPort != 80 {
		t.Fatal("default mismatch")
	}
	if err = loaded.Save(); err != nil {
		t.Fatal(err)
	}
}
func TestLoadReadOnlyAndBOM(t *testing.T) {
	root := t.TempDir()
	if _, e := Load(root); e != nil {
		t.Fatal(e)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatal("read-only load created files")
	}
	dir := filepath.Join(root, "config")
	_ = os.MkdirAll(dir, 0700)
	path := filepath.Join(dir, "panel.json")
	data := append([]byte{0xef, 0xbb, 0xbf}, []byte(`{"autoStart":false,"minimizeToTray":false,"sharedHttpPort":0,"sites":[]}`)...)
	_ = os.WriteFile(path, data, 0600)
	s, e := Load(root)
	if e != nil {
		t.Fatal(e)
	}
	if s.AutoStart || s.MinimizeToTray || s.SharedHTTPPort != 0 {
		t.Fatal("explicit zero/false settings not preserved")
	}
	after, _ := os.ReadFile(path)
	if string(data) != string(after) {
		t.Fatal("load rewrote config")
	}
}
func TestRejectInvalidConfigurationWithoutOverwriting(t *testing.T) {
	for _, body := range []string{`{`, `{"schemaVersion":3}`, `{"dbManagerPort":0}`, `{"sites":[null]}`, `{"sites":[{"id":"../../bad","domain":"a.localhost","directory":"D:/demo","php":"8.2","database":"sqlite","httpPort":8081}]}`} {
		t.Run(body, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "config", "panel.json")
			_ = os.MkdirAll(filepath.Dir(path), 0700)
			_ = os.WriteFile(path, []byte(body), 0600)
			if _, e := Load(root); e == nil {
				t.Fatal("expected validation error")
			}
			after, _ := os.ReadFile(path)
			if string(after) != body {
				t.Fatal("invalid config changed")
			}
		})
	}
}
func TestDomainValidation(t *testing.T) {
	if Defaults(t.TempDir()).PHPDefault != "8.6" {
		t.Fatal("new installs must default to PHP 8.6")
	}
	if len(BundledPHPVersions) != 3 || BundledPHPVersions[0] != "8.4" || BundledPHPVersions[1] != "8.5" || BundledPHPVersions[2] != "8.6" {
		t.Fatal("bundled PHP policy drift")
	}
	for _, version := range append([]string{}, KnownPHPVersions...) {
		if !ValidPHP(version) {
			t.Fatal("supported/legacy branch rejected", version)
		}
	}
	for _, s := range []string{"demo.localhost", "foo-bar.yikai", "a.example.com"} {
		if !ValidDomain(s) {
			t.Error(s)
		}
	}
	for _, s := range []string{"foo", "../../foo", "x\n;", "a_b.localhost", "-a.localhost", "a..localhost"} {
		if ValidDomain(s) {
			t.Error(s)
		}
	}
}
func TestAtomicWriteAndDatabaseName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	for _, v := range []string{"old", "new"} {
		if e := AtomicWrite(path, []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	b, _ := os.ReadFile(path)
	if string(b) != "new" {
		t.Fatal("write failed")
	}
	id := ""
	for range 100 {
		id += "a"
	}
	name := DatabaseName(id)
	if len(name) > 64 || name != DatabaseName(id) || !ValidDatabase(name) {
		t.Fatal(name)
	}
}
