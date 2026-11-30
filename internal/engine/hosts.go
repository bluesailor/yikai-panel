package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func NeedsHosts(domain string) bool {
	return !strings.HasSuffix(strings.ToLower(domain), ".localhost") && !strings.EqualFold(domain, "localhost")
}
func hostsPath() string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", "drivers", "etc", "hosts")
}
func (r *Runtime) HasHosts(domain string) bool {
	if !NeedsHosts(domain) {
		return true
	}
	b, err := os.ReadFile(hostsPath())
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(strings.SplitN(line, "#", 2)[0])
		if len(f) > 1 && f[0] == "127.0.0.1" {
			for _, name := range f[1:] {
				if strings.EqualFold(name, domain) {
					return true
				}
			}
		}
	}
	return false
}

var hostsBlock = regexp.MustCompile(`(?ms)^# BEGIN YIKAI LOCAL\r?\n.*?^# END YIKAI LOCAL(?:\r?\n)?`)

func HostsContents(old string, sites []*settings.Site) (string, error) {
	clean := hostsBlock.ReplaceAllString(old, "")
	entries := []string{}
	for _, s := range sites {
		if !settings.ValidDomain(s.Domain) {
			return "", errors.New("invalid hostname")
		}
		if !NeedsHosts(s.Domain) {
			continue
		}
		for _, line := range strings.Split(clean, "\n") {
			f := strings.Fields(strings.SplitN(line, "#", 2)[0])
			if len(f) < 2 {
				continue
			}
			for _, name := range f[1:] {
				if strings.EqualFold(name, s.Domain) && f[0] != "127.0.0.1" {
					return "", fmt.Errorf("existing hosts entry conflicts: %s", s.Domain)
				}
			}
		}
		entries = append(entries, "127.0.0.1 "+s.Domain)
	}
	if len(entries) == 0 {
		return strings.TrimRight(clean, "\r\n") + "\r\n", nil
	}
	return strings.TrimRight(clean, "\r\n") + "\r\n\r\n# BEGIN YIKAI LOCAL\r\n" + strings.Join(entries, "\r\n") + "\r\n# END YIKAI LOCAL\r\n", nil
}
func (r *Runtime) SyncHosts() error {
	path := hostsPath()
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text, err := HostsContents(string(old), r.Settings.Sites)
	if err != nil {
		return err
	}
	if text == string(old) {
		return nil
	}
	if err = settings.Backup(path, r.Settings.Root); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0644)
}
