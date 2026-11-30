package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetupHandoffIsExplicitAndDurable(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config", "setup-site.txt")
	data := []byte("\xef\xbb\xbfsiteName=默认网站\r\nadminUser=Owner123\r\nadminPassword=Example=123\r\n")
	if err := AtomicWrite(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if s.SetupInstallPending || Exists(s.Path()) || !Exists(path) {
		t.Fatal("read-only load consumed installer input")
	}
	if err = s.ApplySetupFile(); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil || !loaded.SetupInstallPending || loaded.SetupSiteName != "默认网站" || loaded.CMSAdminUser != "Owner123" || loaded.CMSAdminPassword != "Example=123" || Exists(path) {
		t.Fatal("installer values were not saved before consuming file", err)
	}
	if err = loaded.ApplySetupFile(); err != nil {
		t.Fatal(err)
	}
}

func TestSetupInvalidCredentialsAndFailedSave(t *testing.T) {
	s := Defaults(t.TempDir())
	path := filepath.Join(s.Root, "config", "setup-site.txt")
	data := []byte("siteName=Website\nadminUser=bad-name\nadminPassword= padded \n")
	if err := AtomicWrite(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	// A directory at the settings filename makes saving fail reliably.
	if err := os.Mkdir(s.Path(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplySetupFile(); err == nil || !Exists(path) || s.SetupInstallPending {
		t.Fatal("failed save consumed handoff or changed in-memory state", err)
	}
	if err := os.Remove(s.Path()); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplySetupFile(); err != nil {
		t.Fatal(err)
	}
	if s.CMSAdminUser != "admin" || s.CMSAdminPassword != "admin888" {
		t.Fatal("invalid credentials adopted")
	}
}
