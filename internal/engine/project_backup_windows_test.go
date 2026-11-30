package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func TestProjectRestoreRejectsUnsafeArchive(t *testing.T) {
	for _, name := range []string{"files/../outside.php", "files/a:stream", "files/aux.txt", "files/folder./child.php"} {
		t.Run(name, func(t *testing.T) {
			r := testRuntime(t)
			file := filepath.Join(t.TempDir(), "invalid.zip")
			output, err := os.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			archive := zip.NewWriter(output)
			if _, err = archive.Create(name); err != nil {
				t.Fatal(err)
			}
			if err := archive.Close(); err != nil {
				t.Fatal(err)
			}
			if err := output.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := r.RestoreProject(t.Context(), file, "invalid"); err == nil || !strings.Contains(err.Error(), "invalid or duplicate entry") {
				t.Fatalf("unsafe archive was not rejected: %v", err)
			}
			if len(r.Settings.Sites) != 0 || settings.Exists(r.Path("wwwroot", "invalid.localhost")) {
				t.Fatal("failed restore registered or created a project")
			}
		})
	}
}

func TestProjectBackupRoundTrip(t *testing.T) {
	soft := os.Getenv("YIKAI_PROJECT_BACKUP_TEST_SOFT")
	if soft == "" {
		t.Skip("set YIKAI_PROJECT_BACKUP_TEST_SOFT to the bundled soft directory")
	}
	r := testRuntime(t)
	r.Settings.SharedHTTPPort = 0
	r.Settings.PHPPoolSize = 1
	r.Settings.AutoInstallCMS = false
	for _, dir := range []string{"nginx", "php/8.6", "mysql/8.0/bin", "mysql/8.0/lib", "mysql/8.0/share", "mysql/5.7/bin", "mysql/5.7/share"} {
		if err := os.CopyFS(r.Path("soft", dir), os.DirFS(filepath.Join(soft, dir))); err != nil {
			t.Fatalf("copy %s: %v", dir, err)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if err := r.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	for _, driver := range []string{"sqlite", "mysql80", "mysql57"} {
		t.Run(driver, func(t *testing.T) {
			source, err := r.Create(t.Context(), CreateOptions{Name: "backup-" + driver, PHP: "8.6", Database: driver, Template: "php"})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.StartSite(t.Context(), source); err != nil {
				t.Fatal(err)
			}
			isSQLite := driver == "sqlite"
			write := func(relative, content string) {
				t.Helper()
				file := filepath.Join(source.Directory, relative)
				if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("includes/init.php", "<?php\n")
			var php, config string
			if isSQLite {
				config = "<?php define('DB_DRIVER', 'sqlite'); define('DB_PATH', ROOT_PATH . '/storage/database.sqlite');"
				php = "$db = new SQLite3(DB_PATH); echo $db->querySingle('SELECT label FROM backup_witness');"
				_, err = Run(t.Context(), r.Path("soft", "php", "8.6", "php.exe"), "", "-n", "-d", "extension_dir="+r.Path("soft", "php", "8.6", "ext"),
					"-d", "extension=sqlite3", "-r", "$db=new SQLite3($argv[1]); $db->exec(\"CREATE TABLE backup_witness(label TEXT); INSERT INTO backup_witness VALUES ('sqlite-original')\");",
					filepath.Join(source.Directory, filepath.FromSlash(projectSQLite)))
			} else {
				config = fmt.Sprintf("<?php define('DB_DRIVER', 'mysql'); define('DB_HOST', '127.0.0.1'); define('DB_PORT', '%d'); define('DB_NAME', '%s'); define('DB_USER', '%s'); define('DB_PASS', '%s');",
					r.Settings.DatabasePort(driver), source.DatabaseName, r.Settings.MySQLUser, r.Settings.DatabasePassword(driver))
				php = "$db = new PDO('mysql:host='.DB_HOST.';port='.DB_PORT.';dbname='.DB_NAME, DB_USER, DB_PASS); echo $db->query('SELECT label FROM witness_view')->fetchColumn();"
				_, err = r.Query(t.Context(), driver, fmt.Sprintf("USE %s; CREATE TABLE backup_witness(label VARCHAR(100)); INSERT INTO backup_witness VALUES ('%s-original'); CREATE VIEW witness_view AS SELECT label FROM %s.backup_witness;", source.DatabaseName, driver, source.DatabaseName))
			}
			if err != nil {
				t.Fatal(err)
			}
			write("config/config.php", config)
			write("index.php", "<?php define('ROOT_PATH', __DIR__); require __DIR__ . '/config/config.php'; "+php)
			probeProject(t, source, driver+"-original")
			beforeConfig, _ := os.ReadFile(filepath.Join(source.Directory, "config", "config.php"))
			originalRecord := *source
			file := filepath.Join(t.TempDir(), "project.zip")
			if err := r.BackupProject(t.Context(), source, file); err != nil {
				t.Fatal(err)
			}
			if err := r.BackupProject(t.Context(), source, file); err == nil {
				t.Fatal("overwrote an existing backup")
			}
			restored, err := r.RestoreProject(t.Context(), file, "restored-"+driver)
			if err != nil {
				t.Fatal(err)
			}
			target := restored.Site
			if restored.ManualConfig || target.Enabled || target.ID == source.ID || target.HTTPPort == source.HTTPPort ||
				target.Domain == source.Domain || target.Directory == source.Directory || target.DatabaseName == source.DatabaseName {
				t.Fatal("restored project did not receive an independent disabled identity")
			}
			if err := r.StartSite(t.Context(), target); err != nil {
				t.Fatal(err)
			}
			probeProject(t, target, driver+"-original")
			if isSQLite {
				_, err = Run(t.Context(), r.Path("soft", "php", "8.6", "php.exe"), "", "-n", "-d", "extension_dir="+r.Path("soft", "php", "8.6", "ext"),
					"-d", "extension=sqlite3", "-r", "$db=new SQLite3($argv[1]); $db->exec(\"UPDATE backup_witness SET label='sqlite-restored'\");",
					filepath.Join(target.Directory, filepath.FromSlash(projectSQLite)))
			} else {
				_, err = r.query(t.Context(), driver, fmt.Sprintf("UPDATE %s.backup_witness SET label='%s-restored';", target.DatabaseName, driver), *target.DatabaseUser, *target.DatabasePassword)
				if err == nil {
					if _, crossErr := r.query(t.Context(), driver, "SELECT * FROM "+source.DatabaseName+".backup_witness;", *target.DatabaseUser, *target.DatabasePassword); crossErr == nil {
						t.Fatal("restored MySQL user can read the original database")
					}
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			probeProject(t, target, driver+"-restored")
			probeProject(t, source, driver+"-original")
			afterConfig, _ := os.ReadFile(filepath.Join(source.Directory, "config", "config.php"))
			if !bytes.Equal(beforeConfig, afterConfig) || source.Directory != originalRecord.Directory ||
				source.DatabaseName != originalRecord.DatabaseName || source.Enabled != originalRecord.Enabled {
				t.Fatal("original project changed during backup or restore")
			}
			if _, err := r.RestoreProject(t.Context(), file, "restored-"+driver); err == nil {
				t.Fatal("overwrote an existing project")
			}
		})
	}
}

func probeProject(t *testing.T, site *settings.Site, expected string) {
	t.Helper()
	client := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/index.php", site.HTTPPort), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = site.Domain
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != expected {
		t.Fatalf("%s: wanted HTTP 200 with %s, got %d %q (%v)", site.Domain, expected, resp.StatusCode, body, err)
	}
	t.Logf("%s HTTP 200: %s", site.Domain, expected)
}
