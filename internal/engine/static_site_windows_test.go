//go:build windows

package engine

import (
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

func TestStaticProjectWebServers(t *testing.T) {
	soft := os.Getenv("YIKAI_STATIC_TEST_SOFT")
	if soft == "" {
		t.Skip("set YIKAI_STATIC_TEST_SOFT to the bundled soft directory")
	}
	for _, server := range []string{"nginx", "apache"} {
		t.Run(server, func(t *testing.T) {
			r := testRuntime(t)
			r.Settings.WebServer = server
			r.Settings.SharedHTTPPort = 0
			for _, component := range []string{"nginx", "apache"} {
				if component == "nginx" || server == "apache" {
					if err := os.CopyFS(r.Path("soft", component), os.DirFS(filepath.Join(soft, component))); err != nil {
						t.Fatal(err)
					}
				}
			}
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if err := r.Stop(ctx); err != nil {
					t.Error(err)
				}
			})
			site, err := r.Create(t.Context(), CreateOptions{Name: "static-proof", PHP: settings.PHPDisabled})
			if err != nil {
				t.Fatal(err)
			}
			if site.Database != "none" || !settings.Exists(filepath.Join(site.Directory, "index.html")) {
				t.Fatal("static project requires an HTML index and no database")
			}
			if err := os.WriteFile(filepath.Join(site.Directory, "marker.PHP"), []byte("<?php echo 'static-test-marker';"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := r.StartSite(t.Context(), site); err != nil {
				t.Fatal(err)
			}
			if processes := r.Processes(); len(processes) != 1 || processes[0].Key != server {
				t.Fatalf("expected only %s; got %+v", server, processes)
			}
			client := http.Client{Timeout: 5 * time.Second}
			for path, expected := range map[string]int{"/": http.StatusOK, "/marker.PHP": http.StatusForbidden, "/missing.html": http.StatusNotFound} {
				resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", site.HTTPPort, path))
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil || resp.StatusCode != expected || path == "/" && !strings.Contains(string(body), "Static website is ready") || strings.Contains(string(body), "static-test-marker") {
					t.Errorf("%s returned %d, expected %d, read error %v", path, resp.StatusCode, expected, err)
				}
			}
		})
	}
}
