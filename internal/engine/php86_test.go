package engine

import (
	"context"
	"os"
	"testing"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func TestPHP86ConfigurationAndLegacyDefault(t *testing.T) {
	r := testRuntime(t)
	if err := settings.AtomicWrite(r.Path("soft", "php", "8.6", "php-cgi.exe"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if r.InternalPHP() != "8.6" || len(r.InstalledPHPVersions()) != 1 || r.InstalledPHPVersions()[0] != "8.6" {
		t.Fatal("PHP 8.6-only installation is not usable")
	}
	path, err := r.ConfigPath("php8.6")
	if err != nil || path != r.Path("soft", "php", "8.6", "php.ini") {
		t.Fatal("PHP 8.6 configuration is not managed", err)
	}
	if err = settings.AtomicWrite(r.Path("soft", "php", "8.3", "php-cgi.exe"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	r.Settings.PHPDefault = "8.3"
	if _, err = r.Create(context.Background(), CreateOptions{Name: "legacy", PHP: "8.3", Database: "sqlite"}); err != nil {
		t.Fatal(err)
	}
	if err = r.Settings.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := settings.Load(r.Settings.Root)
	if err != nil || loaded.PHPDefault != "8.3" || len(loaded.Sites) != 1 || loaded.Sites[0].PHP != "8.3" {
		t.Fatal("adding PHP 8.6 changed an existing default or project version", err)
	}
	if _, err = os.Stat(r.Path("soft", "php", "8.3", "php-cgi.exe")); err != nil {
		t.Fatal("legacy component was removed", err)
	}
}
