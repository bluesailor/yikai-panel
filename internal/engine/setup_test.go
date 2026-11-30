package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func TestSetupPreservesExistingProject(t *testing.T) {
	r := testRuntime(t)
	site, err := r.Create(context.Background(), CreateOptions{Name: settings.DefaultCMSDomain, Database: "sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	r.Settings.SetupInstallPending = true
	if err = r.CompleteSetupSite(context.Background()); err == nil {
		t.Fatal("conflicting project was not protected")
	}
	b, err := os.ReadFile(filepath.Join(site.Directory, "index.php"))
	if err != nil || string(b) != BlankPHPIndex || site.Template != "php" || site.Enabled {
		t.Fatal("existing project changed", err)
	}
	loaded, err := settings.Load(r.Settings.Root)
	if err != nil || loaded.SetupInstallPending {
		t.Fatal("setup would retry automatically after failure", err)
	}
}

func TestSetupPreservesUnregisteredFiles(t *testing.T) {
	r := testRuntime(t)
	path := r.Path("wwwroot", settings.DefaultCMSDomain, "index.php")
	if err := settings.AtomicWrite(path, []byte("existing user content"), 0600); err != nil {
		t.Fatal(err)
	}
	r.Settings.SetupInstallPending = true
	if err := r.CompleteSetupSite(context.Background()); err == nil {
		t.Fatal("existing folder was not protected")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "existing user content" || len(r.Settings.Sites) != 0 {
		t.Fatal("existing unregistered site changed", err)
	}
}
