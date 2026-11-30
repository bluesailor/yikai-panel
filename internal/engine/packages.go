package engine

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

const cmsCheck = "https://update.yikaicms.com/api/update/check.php"

func get(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "YikaiPanel-Go/0.1")
	c := &http.Client{Timeout: 5 * time.Minute}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, req.URL.Host)
	}
	if resp.ContentLength > limit {
		return nil, errors.New("response exceeds size limit")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("response exceeds size limit")
	}
	return b, err
}

var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+(?:\.[0-9]+){0,2}$`)

func DetectVersion(dir string) (string, string) {
	for _, p := range []struct{ file, product, pattern string }{{filepath.Join("config", "version.php"), "YikaiCMS", `CMS_VERSION['"]\s*,\s*['"]([0-9.]+)['"]`}, {filepath.Join("wp-includes", "version.php"), "WordPress", `\$wp_version\s*=\s*['"]([0-9.]+)['"]`}} {
		b, err := os.ReadFile(filepath.Join(dir, p.file))
		if err == nil {
			m := regexp.MustCompile(p.pattern).FindStringSubmatch(string(b))
			if m != nil && versionRE.MatchString(m[1]) {
				return p.product, m[1]
			}
		}
	}
	return "", ""
}
func compareVersion(a, b string) int {
	aa, bb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(aa), len(bb)); i++ {
		av, bv := 0, 0
		if i < len(aa) {
			av, _ = strconv.Atoi(aa[i])
		}
		if i < len(bb) {
			bv, _ = strconv.Atoi(bb[i])
		}
		if av > bv {
			return 1
		}
		if av < bv {
			return -1
		}
	}
	return 0
}

type cmsResponse struct {
	Code int `json:"code"`
	Data struct {
		Latest    string `json:"latest_version"`
		URL       string `json:"download_url"`
		Hash      string `json:"hash"`
		HasUpdate *bool  `json:"has_update"`
		Access    *struct {
			Allowed bool `json:"allowed"`
		} `json:"upgrade_access"`
	} `json:"data"`
}
type wpResponse struct {
	Offers []struct{ Version, Download, Locale string }
}

func httpsHost(address, domain string, subdomains bool) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && u.User == nil && (strings.EqualFold(u.Hostname(), domain) || subdomains && strings.HasSuffix(strings.ToLower(u.Hostname()), "."+domain))
}
func (r *Runtime) Package(ctx context.Context, kind string, refresh bool) (string, error) {
	if kind == "wordpress" {
		locale := "zh_CN"
		if r.Settings.Language == "en" {
			locale = "en_US"
		}
		if r.Settings.Language == "ja" {
			locale = "ja"
		}
		b, err := get(ctx, "https://api.wordpress.org/core/version-check/1.7/?locale="+locale, 65536)
		if err != nil {
			return "", err
		}
		var wp wpResponse
		if err = json.Unmarshal(b, &wp); err != nil || len(wp.Offers) == 0 {
			return "", errors.New("invalid WordPress release response")
		}
		offer := wp.Offers[0]
		if !versionRE.MatchString(offer.Version) || !httpsHost(offer.Download, "wordpress.org", true) || !regexp.MustCompile(`^[a-zA-Z_]+$`).MatchString(offer.Locale) {
			return "", errors.New("invalid WordPress release")
		}
		target := r.Path("soft", "cache", "wordpress-"+offer.Locale+"-"+offer.Version)
		if settings.Exists(filepath.Join(target, "wp-config-sample.php")) {
			return target, nil
		}
		checksum, err := get(ctx, offer.Download+".sha1", 200)
		if err != nil {
			return "", err
		}
		return r.downloadPackage(ctx, offer.Download, strings.TrimSpace(string(checksum)), "sha1", target, "wordpress")
	}
	local := r.Path("soft", "packages", "yikaicms")
	_, localVersion := DetectVersion(local)
	entries, _ := filepath.Glob(r.Path("soft", "cache", "yikaicms-*"))
	for _, path := range entries {
		product, v := DetectVersion(path)
		if product == "YikaiCMS" && (localVersion == "" || compareVersion(v, localVersion) > 0) {
			local, localVersion = path, v
		}
	}
	r.Log("YikaiCMS: checking package version")
	query := cmsCheck + "?version=" + url.QueryEscape(localVersion) + "&channel=stable&domain=localhost&site_name=&php=" + url.QueryEscape(r.InternalPHP()) + "&source=yikai-panel"
	b, err := get(ctx, query, 65536)
	if err == nil {
		var response cmsResponse
		if json.Unmarshal(b, &response) == nil && response.Code == 0 && versionRE.MatchString(response.Data.Latest) {
			d := response.Data
			if !refresh && localVersion != "" && compareVersion(localVersion, d.Latest) >= 0 {
				return local, nil
			}
			target := r.Path("soft", "cache", "yikaicms-"+d.Latest)
			if settings.Exists(filepath.Join(target, "config", "version.php")) {
				return target, nil
			}
			if httpsHost(d.URL, "update.yikaicms.com", false) && strings.HasPrefix(d.Hash, "sha256:") {
				if result, e := r.downloadPackage(ctx, d.URL, strings.TrimPrefix(d.Hash, "sha256:"), "sha256", target, "yikaicms"); e == nil {
					return result, nil
				} else {
					err = e
				}
			}
		}
	}
	if localVersion != "" && !refresh {
		r.Log("Latest CMS package unavailable; using local version " + localVersion)
		return local, nil
	}
	address := r.Settings.CMSPackageURL
	if !httpsHost(address, "down.yikai.cn", true) {
		u, e := url.Parse(address)
		if e != nil || u.Scheme != "https" || u.Host == "" {
			return "", errors.New("CMS package URL must use HTTPS")
		}
	}
	// The configured mirror does not publish a checksum. Validate structure and version,
	// matching the C# mirror fallback; never treat this as cryptographic verification.
	r.Log("CMS mirror: structure validation (no vendor checksum)")
	return r.downloadPackage(ctx, address, "", "", "", "yikaicms")
}
func (r *Runtime) downloadPackage(ctx context.Context, address, checksum, algorithm, target, kind string) (string, error) {
	if checksum != "" {
		raw, err := hex.DecodeString(checksum)
		want := 32
		if algorithm == "sha1" {
			want = 20
		}
		if err != nil || len(raw) != want {
			return "", errors.New("invalid package checksum")
		}
	}
	if err := os.MkdirAll(r.Path("soft", "cache"), 0700); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(r.Path("soft", "cache"), ".download-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	r.Log("Downloading " + kind)
	archive := filepath.Join(work, "package.zip")
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "YikaiPanel-Go/0.1")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("package HTTP %d", response.StatusCode)
	}
	if response.ContentLength > 200<<20 {
		return "", errors.New("package too large")
	}
	output, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	var h hash.Hash = sha256.New()
	if algorithm == "sha1" {
		h = sha1.New()
	}
	count, copyErr := io.Copy(io.MultiWriter(output, h), io.LimitReader(response.Body, (200<<20)+1))
	closeErr := output.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if count > 200<<20 {
		return "", errors.New("package too large")
	}
	if response.ContentLength >= 0 && count != response.ContentLength {
		return "", errors.New("incomplete package download")
	}
	if checksum != "" {
		if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), checksum) {
			return "", errors.New("package checksum mismatch")
		}
	}
	content := filepath.Join(work, "content")
	if err = ExtractZIP(archive, content); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(content)
	if err != nil {
		return "", err
	}
	if len(entries) == 1 && entries[0].IsDir() {
		content = filepath.Join(content, entries[0].Name())
	}
	if kind == "yikaicms" {
		product, version := DetectVersion(content)
		if product != "YikaiCMS" {
			return "", errors.New("invalid CMS package structure")
		}
		if target == "" {
			target = r.Path("soft", "cache", "yikaicms-"+version)
		}
	} else if !settings.Exists(filepath.Join(content, "wp-config-sample.php")) {
		return "", errors.New("invalid WordPress package structure")
	}
	if settings.Exists(target) {
		return target, nil
	}
	if err = os.Rename(content, target); err != nil {
		return "", err
	}
	return target, nil
}
func ExtractZIP(archive, destination string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) > 100000 {
		return errors.New("too many files in package")
	}
	var total uint64
	for _, f := range z.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		for _, part := range strings.Split(strings.TrimSuffix(name, "/"), "/") {
			if part == ".." || strings.TrimRight(part, ". ") != part {
				return errors.New("unsafe Windows archive path")
			}
			base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
			if settings.OneOf(base, "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9") {
				return errors.New("reserved Windows archive path")
			}
		}
		if strings.ContainsAny(name, ":\x00") || strings.HasPrefix(name, "/") {
			return errors.New("unsafe archive path")
		}
		clean := filepath.Clean(filepath.FromSlash(name))
		if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) || filepath.IsAbs(clean) {
			return errors.New("archive path escapes destination")
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return errors.New("archive links are not allowed")
		}
		total += f.UncompressedSize64
		if total > 1<<30 || f.UncompressedSize64 > 512<<20 {
			return errors.New("expanded package too large")
		}
		target := filepath.Join(destination, clean)
		if f.FileInfo().IsDir() {
			if err = os.MkdirAll(target, 0700); err != nil {
				return err
			}
			continue
		}
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			in.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
		closeErr := out.Close()
		in.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
func (r *Runtime) CheckSiteUpdate(ctx context.Context, s *settings.Site) (string, error) {
	product, current := DetectVersion(s.Directory)
	if product == "" {
		return "", errors.New("no supported application version found")
	}
	if product == "YikaiCMS" {
		b, err := get(ctx, cmsCheck+"?version="+url.QueryEscape(current)+"&channel=stable&domain="+url.QueryEscape(s.Domain)+"&site_name=&php="+url.QueryEscape(s.PHP), 65536)
		if err != nil {
			return "", err
		}
		var result cmsResponse
		if err = json.Unmarshal(b, &result); err != nil || result.Code != 0 || result.Data.HasUpdate == nil {
			return "", errors.New("invalid CMS update response")
		}
		if result.Data.Access != nil && !result.Data.Access.Allowed {
			return fmt.Sprintf("%s %s: upgrade restricted", product, current), nil
		}
		if !versionRE.MatchString(result.Data.Latest) {
			return "", errors.New("invalid version")
		}
		return fmt.Sprintf("%s %s → %s", product, current, result.Data.Latest), nil
	}
	b, err := get(ctx, "https://api.wordpress.org/core/version-check/1.7/?version="+url.QueryEscape(current), 65536)
	if err != nil {
		return "", err
	}
	var wp wpResponse
	if json.Unmarshal(b, &wp) != nil || len(wp.Offers) == 0 || !versionRE.MatchString(wp.Offers[0].Version) {
		return "", errors.New("invalid WordPress update response")
	}
	return "WordPress " + current + " → " + wp.Offers[0].Version, nil
}
