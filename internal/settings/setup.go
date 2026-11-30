package settings

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const DefaultCMSDomain = "yikaicms.localhost"

// ApplySetupFile is called only under the operation lock before an explicit
// environment start. Diagnostics and merely opening the panel stay read-only.
func (s *Settings) ApplySetupFile() error {
	path := filepath.Join(s.Root, "config", "setup-site.txt")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 65536 {
		return errors.New("invalid setup-site.txt")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !utf8.Valid(b) {
		return errors.New("setup-site.txt must be UTF-8")
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})), "\n") {
		key, value, found := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if found {
			values[strings.ToLower(strings.TrimSpace(key))] = value
		}
	}
	old := *s
	if user := values["adminuser"]; regexp.MustCompile(`^[A-Za-z0-9]{4,20}$`).MatchString(user) {
		s.CMSAdminUser = user
	}
	if password := values["adminpassword"]; utf8.RuneCountInString(password) >= 6 && utf8.RuneCountInString(password) <= 64 && password == strings.TrimSpace(password) && strings.IndexFunc(password, unicode.IsControl) < 0 {
		s.CMSAdminPassword = password
	}
	name := []rune(strings.TrimSpace(values["sitename"]))
	if len(name) > 100 {
		name = name[:100]
	}
	s.SetupSiteName, s.SetupInstallPending = string(name), true
	if err = s.Save(); err != nil {
		*s = old
		return err
	}
	// Consume only after settings are durable, never on a failed save.
	return os.Remove(path)
}
