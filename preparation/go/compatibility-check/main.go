// Read the original configuration without changing it; exercise Go saving only
// in a fresh isolated directory and report keys, never configuration values.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	source := flag.String("source", "", "original installation root, read only")
	target := flag.String("target", "", "new isolated output directory")
	flag.Parse()
	if *source == "" || *target == "" {
		return fmt.Errorf("source and target are required")
	}
	sourceRoot, err := filepath.Abs(*source)
	if err != nil {
		return err
	}
	targetRoot, err := filepath.Abs(*target)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(sourceRoot, targetRoot)
	if err != nil || rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("target must be separate from original installation")
	}
	path := filepath.Join(sourceRoot, "config", "panel.json")
	before, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s, err := settings.Load(sourceRoot)
	if err != nil {
		return err
	}
	if err = os.Mkdir(targetRoot, 0700); err != nil {
		return err
	}
	missingPHP := []string{}
	missingSites := 0
	for _, site := range s.Sites {
		if !settings.Exists(site.Directory) {
			missingSites++
		}
		if !settings.Exists(filepath.Join(sourceRoot, "soft", "php", site.PHP, "php-cgi.exe")) {
			missingPHP = append(missingPHP, site.ID)
		}
	}
	s.Root = targetRoot
	if err = s.Save(); err != nil {
		return err
	}
	copyData, err := os.ReadFile(s.Path())
	if err != nil {
		return err
	}
	var original, saved map[string]any
	if err = json.Unmarshal(bytes.TrimPrefix(before, []byte{0xef, 0xbb, 0xbf}), &original); err != nil {
		return err
	}
	if err = json.Unmarshal(copyData, &saved); err != nil {
		return err
	}
	changed, added := []string{}, []string{}
	for key, value := range original {
		if key != "root" && !reflect.DeepEqual(value, saved[key]) {
			changed = append(changed, key)
		}
	}
	for key := range saved {
		if _, exists := original[key]; !exists {
			added = append(added, key)
		}
	}
	sort.Strings(changed)
	sort.Strings(added)
	after, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	report := struct {
		SourceUnchanged bool     `json:"sourceUnchanged"`
		OriginalSHA256  string   `json:"originalSha256"`
		Sites           int      `json:"sites"`
		ChangedKeys     []string `json:"changedExistingKeys"`
		AddedKeys       []string `json:"addedDefaultKeys"`
		MissingSites    int      `json:"missingSiteDirectories"`
		MissingPHP      []string `json:"sitesWithMissingPHP"`
		Note            string   `json:"note"`
	}{bytes.Equal(before, after), fmt.Sprintf("%x", sha256.Sum256(before)), len(s.Sites), changed, added, missingSites, missingPHP, "Configuration round trip only; no services started, site files or databases copied. Isolated config retains original paths and must not be used to start services."}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err = settings.AtomicWrite(filepath.Join(targetRoot, "compatibility.json"), b, 0600); err != nil {
		return err
	}
	fmt.Println(string(b))
	if !report.SourceUnchanged || len(changed) != 0 {
		return fmt.Errorf("configuration compatibility requires review")
	}
	return nil
}
