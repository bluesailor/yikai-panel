package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func TestNewProjectDefaultsToBlank(t *testing.T) {
	r := testRuntime(t)
	site, err := r.Create(context.Background(), CreateOptions{Name: "blank", Database: "sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	if site.Template != "php" || site.Enabled {
		t.Fatal("new project must be blank and stopped")
	}
	b, err := os.ReadFile(filepath.Join(site.Directory, "index.php"))
	if err != nil || string(b) != BlankPHPIndex {
		t.Fatal("unexpected blank scaffold", err)
	}
	for _, kind := range []string{"yikaicms", "wordpress"} {
		if _, err = r.Create(context.Background(), CreateOptions{Name: "direct-" + kind, Template: kind, Database: "mysql80"}); err == nil {
			t.Fatal("applications must be installed after project creation")
		}
	}
}
func TestApplicationInstallPreservesExistingContent(t *testing.T) {
	r := testRuntime(t)
	site, err := r.Create(context.Background(), CreateOptions{Name: "existing", Database: "sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(site.Directory, "index.php")
	content := "<?php echo 'user project';"
	if err = os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err = r.InstallApplication(context.Background(), site, "yikaicms"); err == nil || !strings.Contains(err.Error(), "existing files") {
		t.Fatal("nonempty project not protected", err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != content || site.Template != "php" {
		t.Fatal("existing project was changed")
	}
}
func TestApplicationChoicesAndStorageGuard(t *testing.T) {
	r := testRuntime(t)
	site, err := r.Create(context.Background(), CreateOptions{Name: "guarded", Database: "sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.InstallApplication(context.Background(), site, "wordpress"); err == nil || !strings.Contains(err.Error(), "MySQL") {
		t.Fatal("WordPress must require MySQL", err)
	}
	if err = r.InstallApplication(context.Background(), site, "other"); err == nil {
		t.Fatal("unknown application accepted")
	}
	if err = settings.AtomicWrite(filepath.Join(site.Directory, "storage", "important.txt"), []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = applicationFolderReady(site.Directory); err == nil {
		t.Fatal("nonempty storage accepted")
	}
}
