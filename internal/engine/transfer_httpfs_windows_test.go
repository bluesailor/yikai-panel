//go:build windows

package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestTransferHTTPFSOperations(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	call := func(method, operation, name, query, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/"+operation+"/"+url.PathEscape(name)+query, strings.NewReader(body))
		w := httptest.NewRecorder()
		serveTransferFiles(w, r, root)
		if w.Code != status {
			t.Fatalf("%s %s for %q returned %d, want %d (%s)", method, operation, name, w.Code, status, w.Body)
		}
		return w.Body.String()
	}
	call(http.MethodPost, "mkdir", "/folder with space", "", "", http.StatusOK)
	name := "/folder with space/网页 50%.html"
	call(http.MethodPost, "create", name, "", "hello", http.StatusCreated)
	appendFlags := "?flags=" + strconv.Itoa(os.O_WRONLY|os.O_APPEND)
	call(http.MethodPost, "create", name, appendFlags, " world", http.StatusCreated)
	if got := call(http.MethodGet, "open", name, "?offset=6", "", http.StatusOK); got != "world" {
		t.Fatalf("download returned %q", got)
	}
	files := call(http.MethodGet, "readdir", "/folder with space", "", "", http.StatusOK)
	var infos []transferFileInfo
	if err := json.Unmarshal([]byte(files), &infos); err != nil || len(infos) != 1 || infos[0].Name != "网页 50%.html" || infos[0].Size != 11 {
		t.Fatalf("unexpected directory listing %q (%v)", files, err)
	}
	target := "/folder with space/index.html"
	call(http.MethodPatch, "rename", name, "?target="+url.QueryEscape(target), "", http.StatusOK)
	call(http.MethodDelete, "remove", target, "", "", http.StatusOK)
	call(http.MethodGet, "stat", target, "", "", http.StatusNotFound)
	call(http.MethodGet, "readdir", "/", "", "", http.StatusOK)
}
