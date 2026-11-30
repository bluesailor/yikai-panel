//go:build windows

package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"golang.org/x/sys/windows"
)

const TransferService = "sftpgo"
const transferAdmin = "yikai-panel-admin"
const TransferSource = "https://github.com/drakkan/sftpgo"

var transferVersion = regexp.MustCompile(`^SFTPGo ([0-9]+\.[0-9]+\.[0-9]+)(?:[-\s]|$)`)

type TransferOptions struct {
	SFTPPort, FTPPort, FTPSPort, AdminPort int
	PassiveStart, PassiveEnd               int
	LAN, FTP, FTPS                         bool
	Certificate, Key, PassiveHost          string
}

type TransferAccount struct {
	Username    string              `json:"username"`
	Home        string              `json:"home_dir"`
	Status      int                 `json:"status"`
	Permissions map[string][]string `json:"permissions"`
	Password    string              `json:"password,omitempty"`
	PublicKeys  []string            `json:"public_keys"`
	Project     string              `json:"-"`
	Info        string              `json:"additional_info"`
	Filesystem  *transferFilesystem `json:"filesystem,omitempty"`
}

func (r *Runtime) TransferComponent() string {
	return r.Path("soft", TransferService, "sftpgo.exe")
}

func (r *Runtime) transferDir(parts ...string) string {
	return r.Path(append([]string{"data", "file-transfer"}, parts...)...)
}

func (r *Runtime) TransferProjectDirectory(site *settings.Site) string {
	return r.transferDir("projects", site.Domain)
}

func (r *Runtime) TransferOptions() (TransferOptions, error) {
	o := TransferOptions{SFTPPort: 2022, FTPPort: 21, FTPSPort: 2121, AdminPort: 18785, PassiveStart: 50000, PassiveEnd: 50009}
	b, err := os.ReadFile(r.transferDir("panel-options.json"))
	if errors.Is(err, os.ErrNotExist) {
		return o, nil
	}
	if err != nil {
		return o, err
	}
	return o, json.Unmarshal(b, &o)
}

func (o TransferOptions) listenerPorts() []int {
	ports := []int{o.SFTPPort, o.AdminPort}
	if o.FTPS {
		ports = append(ports, o.FTPSPort)
	}
	if o.FTP {
		ports = append(ports, o.FTPPort)
	}
	return ports
}

func (r *Runtime) TransferListening(o TransferOptions) bool {
	for _, port := range o.listenerPorts() {
		if !r.ServiceListening(TransferService, port) {
			return false
		}
	}
	port, err := r.savedTransferFilesystemPort()
	return err == nil && (port == 0 || r.ServiceListening(transferFilesystemService, port))
}

func (r *Runtime) StartTransfer(ctx context.Context, o TransferOptions) (err error) {
	if r.Alive(TransferService) {
		return errors.New("stop file transfer before changing its settings")
	}
	if !settings.Exists(r.TransferComponent()) {
		return fmt.Errorf("place the official SFTPGo portable component at %s", r.TransferComponent())
	}
	componentDir := filepath.Dir(r.TransferComponent())
	if !settings.Exists(filepath.Join(componentDir, "templates", "email", "reset-password.html")) {
		return fmt.Errorf("extract the complete SFTPGo portable archive to %s", componentDir)
	}
	ports := o.listenerPorts()
	if o.FTPS {
		if !filepath.IsAbs(o.Certificate) || !filepath.IsAbs(o.Key) {
			return errors.New("FTPS requires absolute paths to a PEM certificate and private key")
		}
		if _, err = tls.LoadX509KeyPair(o.Certificate, o.Key); err != nil {
			return fmt.Errorf("FTPS certificate and private key: %w", err)
		}
	}
	if o.FTP || o.FTPS {
		if o.PassiveStart < 1 || o.PassiveEnd > 65535 || o.PassiveEnd < o.PassiveStart || o.PassiveEnd-o.PassiveStart > 1000 {
			return errors.New("invalid FTP/FTPS passive port range")
		}
		for port := o.PassiveStart; port <= o.PassiveEnd; port++ {
			ports = append(ports, port)
		}
	}
	seen := map[int]bool{}
	for _, port := range ports {
		if port < 1 || port > 65535 || seen[port] {
			return fmt.Errorf("invalid or repeated file transfer port: %d", port)
		}
		seen[port] = true
		if pid := platform.ListenerPID(port); pid != 0 {
			return fmt.Errorf("file transfer port %d is in use by %s", port, platform.DescribePID(pid))
		}
	}
	if err = os.MkdirAll(r.transferDir(), 0700); err != nil {
		return err
	}
	if err = checkTransferDirectory(r.transferDir()); err != nil {
		return err
	}
	if err = protectTransferDirectory(r.transferDir()); err != nil {
		return fmt.Errorf("protect file transfer account data: %w", err)
	}
	version, err := Run(ctx, r.TransferComponent(), "", "--version")
	if err != nil {
		return err
	}
	match := transferVersion.FindStringSubmatch(version)
	if len(match) != 2 {
		return errors.New("could not identify the installed SFTPGo release")
	}
	// Upstream's additional terms require a corresponding-source offer to
	// remote users as well as attribution in the panel.
	banner := r.transferDir("source-banner.txt")
	attribution := "File transfer powered by SFTPGo, by Nicola Murino and contributors.\n" +
		"Corresponding source: " + TransferSource + "/tree/v" + match[1] + "\n"
	if err = settings.AtomicWrite(banner, []byte(attribution), 0600); err != nil {
		return err
	}
	admin, err := r.transferSecret(true)
	if err != nil {
		return err
	}
	address := "127.0.0.1"
	if o.LAN {
		address = "0.0.0.0"
	}
	type object = map[string]any
	ftpBindings := []object{}
	if o.FTPS {
		ftpBindings = append(ftpBindings, object{"port": o.FTPSPort, "address": address, "tls_mode": 1,
			"certificate_file": o.Certificate, "certificate_key_file": o.Key, "apply_proxy_config": false, "passive_host": o.PassiveHost})
	}
	if o.FTP {
		ftpBindings = append(ftpBindings, object{"port": o.FTPPort, "address": address, "tls_mode": 0,
			"apply_proxy_config": false, "passive_host": o.PassiveHost})
	}
	if len(ftpBindings) == 0 {
		ftpBindings = []object{{"port": 0}}
	}
	config := object{
		"common":        object{"defender": object{"enabled": true}},
		"data_provider": object{"driver": "bolt", "name": "accounts.db", "create_default_admin": true},
		"sftpd": object{"bindings": []object{{"port": o.SFTPPort, "address": address, "apply_proxy_config": false}},
			"enabled_ssh_commands": []string{}, "keyboard_interactive_authentication": false, "login_banner_file": banner},
		"ftpd": object{"bindings": ftpBindings,
			"disable_active_mode": true, "passive_port_range": object{"start": o.PassiveStart, "end": o.PassiveEnd}, "banner_file": banner},
		"httpd": object{"templates_path": filepath.Join(componentDir, "templates"), "bindings": []object{{"port": o.AdminPort, "address": "127.0.0.1",
			"enable_web_admin": false, "enable_web_client": false, "enable_rest_api": true, "render_openapi": false}}},
		"smtp":      object{"templates_path": filepath.Join(componentDir, "templates")},
		"webdavd":   object{"bindings": []object{{"port": 0}}},
		"telemetry": object{"bind_port": 0},
	}
	for name, value := range map[string]any{"server.json": config, "panel-options.json": o} {
		body, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return err
		}
		if err = settings.AtomicWrite(r.transferDir(name), body, 0600); err != nil {
			return err
		}
	}
	env := slices.DeleteFunc(os.Environ(), func(item string) bool {
		return strings.HasPrefix(strings.ToUpper(item), "SFTPGO_")
	})
	env = append(env, "SFTPGO_DEFAULT_ADMIN_USERNAME="+transferAdmin, "SFTPGO_DEFAULT_ADMIN_PASSWORD="+admin)
	if _, err = r.transferFilesystemPort(ctx, o, false); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, r.StopTransfer(context.Background()))
		}
	}()
	if err = r.startWithEnv(TransferService, r.TransferComponent(), env, "serve", "--config-dir", r.transferDir(),
		"--config-file", "server.json", "--log-file-path", r.Path("logs", "file-transfer.log"), "--log-level", "info"); err != nil {
		return err
	}
	for _, port := range o.listenerPorts() {
		if err = r.waitPort(ctx, TransferService, port); err != nil {
			return err
		}
	}
	_, err = r.transferToken(ctx, o.AdminPort)
	return err
}

func (r *Runtime) StopTransfer(ctx context.Context) error {
	if err := r.stopProcess(ctx, TransferService); err != nil {
		return err
	}
	return r.stopProcess(ctx, transferFilesystemService)
}

func protectTransferDirectory(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// The Windows portable backend does not reliably enforce its root across
// junctions. Managed transfer homes are outside the document root and may
// contain regular files and directories only. Remote accounts cannot create links.
func checkTransferDirectory(path string) error {
	return filepath.WalkDir(path, func(current string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := windows.UTF16PtrFromString(current)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(name)
		if err != nil {
			return err
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("file transfer data contains a junction or other reparse point: %s", current)
		}
		return nil
	})
}

func (r *Runtime) transferSecret(create bool) (string, error) {
	path := r.transferDir("admin.dpapi")
	data, err := os.ReadFile(path)
	if create && errors.Is(err, os.ErrNotExist) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return "", err
		}
		secret := hex.EncodeToString(key)
		in := windows.DataBlob{Size: uint32(len(secret)), Data: unsafe.SliceData([]byte(secret))}
		var out windows.DataBlob
		if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
			return "", err
		}
		defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
		return secret, settings.AtomicWrite(path, unsafe.Slice(out.Data, out.Size), 0600)
	}
	if err != nil {
		return "", err
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: unsafe.SliceData(data)}
	var out windows.DataBlob
	if err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", fmt.Errorf("unlock file transfer configuration with the Windows account that first enabled it: %w", err)
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}

var transferHTTP = &http.Client{
	Timeout:       5 * time.Second,
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (r *Runtime) transferRequest(ctx context.Context, port int, method, path, token string, payload, result any) error {
	if !r.owns(TransferService, platform.ListenerPID(port)) {
		return errors.New("start the file transfer service first")
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d/api/v2/%s", port, path), body)
	if err != nil {
		return err
	}
	if token == "" {
		secret, err := r.transferSecret(false)
		if err != nil {
			return err
		}
		req.SetBasicAuth(transferAdmin, secret)
	} else {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := transferHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var detail struct{ Message string }
		_ = json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&detail)
		return fmt.Errorf("file transfer service: %s %s", resp.Status, detail.Message)
	}
	if result != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(result)
	}
	return nil
}

func (r *Runtime) transferToken(ctx context.Context, port int) (string, error) {
	var response struct {
		Token string `json:"access_token"`
	}
	err := r.transferRequest(ctx, port, http.MethodGet, "token", "", nil, &response)
	if err == nil && response.Token == "" {
		err = errors.New("file transfer service returned an empty token")
	}
	return response.Token, err
}

func (r *Runtime) TransferAccounts(ctx context.Context) ([]TransferAccount, error) {
	o, err := r.TransferOptions()
	if err != nil {
		return nil, err
	}
	token, err := r.transferToken(ctx, o.AdminPort)
	if err != nil {
		return nil, err
	}
	return r.transferAccounts(ctx, o.AdminPort, token)
}

func (r *Runtime) transferAccounts(ctx context.Context, port int, token string) ([]TransferAccount, error) {
	var accounts []TransferAccount
	for {
		var page []TransferAccount
		if err := r.transferRequest(ctx, port, http.MethodGet, fmt.Sprintf("users?limit=100&offset=%d", len(accounts)), token, nil, &page); err != nil {
			return nil, err
		}
		for i := range page {
			account := &page[i]
			if project, ok := strings.CutPrefix(account.Info, transferProjectPrefix); ok {
				account.Project = project
			}
			if id := transferAccountBindingID(account.Filesystem); id != "" {
				binding, err := r.readTransferBinding(id)
				account.Home = binding.Directory
				if err != nil {
					r.Log("Upload folder unavailable for " + account.Username)
				}
			}
		}
		accounts = append(accounts, page...)
		if len(page) < 100 {
			return accounts, nil
		}
	}
}

var transferUsername = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
var transferUsernamePrefix = regexp.MustCompile(`[^a-z0-9._-]`)

func GenerateTransferUsername(project string) (string, error) {
	prefix := transferUsernamePrefix.ReplaceAllString(strings.ToLower(strings.TrimSpace(project)), "-")
	prefix = strings.Trim(prefix, "-._")
	if prefix == "" {
		prefix = "ftp"
	}
	var suffix [5]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return prefix[:min(len(prefix), 53)] + "-" + hex.EncodeToString(suffix[:]), nil
}

func (r *Runtime) CheckNewTransferUsername(ctx context.Context, username string) error {
	if !transferUsername.MatchString(username) {
		return errors.New("invalid file transfer username")
	}
	accounts, err := r.TransferAccounts(ctx)
	if err != nil {
		return err
	}
	for _, account := range accounts {
		if strings.EqualFold(username, account.Username) {
			return errors.New("file transfer username already exists")
		}
	}
	return nil
}

func ValidateTransferPassword(password string) error {
	if password == "" {
		return nil
	}
	if utf8.RuneCountInString(password) < 8 ||
		!strings.ContainsFunc(password, unicode.IsUpper) ||
		!strings.ContainsFunc(password, unicode.IsLower) {
		return errors.New("use at least 8 characters with uppercase and lowercase letters")
	}
	return nil
}

func GenerateTransferPassword() (string, error) {
	const digits = "0123456789"
	const symbols = "@!#$"
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz" + digits + symbols
	var password [16]byte
	limit := big.NewInt(int64(len(alphabet)))
	for {
		for i := range password {
			index, err := rand.Int(rand.Reader, limit)
			if err != nil {
				return "", err
			}
			password[i] = alphabet[index.Int64()]
		}
		value := string(password[:])
		if ValidateTransferPassword(value) == nil && strings.ContainsAny(value, digits) && strings.ContainsAny(value, symbols) {
			return value, nil
		}
	}
}

func (r *Runtime) SaveTransferAccount(ctx context.Context, project string, account TransferAccount, write, update bool) error {
	if !transferUsername.MatchString(account.Username) {
		return errors.New("use a username starting with a letter or number (up to 64 letters, numbers, dots, underscores or hyphens)")
	}
	if err := ValidateTransferPassword(account.Password); err != nil {
		return err
	}
	if !update && account.Password == "" && len(account.PublicKeys) == 0 {
		return errors.New("enter a password or SSH public key")
	}
	site, err := r.Settings.Find(project)
	if err != nil {
		return err
	}
	if !settings.ValidDomain(site.Domain) {
		return errors.New("project has an invalid domain")
	}
	permissions := []string{"list", "download"}
	if write {
		permissions = append(permissions, "upload", "overwrite", "create_dirs", "rename", "delete")
	}
	account.Permissions = map[string][]string{"/": permissions}
	o, err := r.TransferOptions()
	if err != nil {
		return err
	}
	token, err := r.transferToken(ctx, o.AdminPort)
	if err != nil {
		return err
	}
	if err := checkTransferDirectory(r.transferDir()); err != nil {
		return err
	}
	accounts, err := r.transferAccounts(ctx, o.AdminPort, token)
	if err != nil {
		return err
	}
	var oldID string
	for _, stored := range accounts {
		if strings.EqualFold(stored.Username, account.Username) {
			if !update {
				return errors.New("file transfer username already exists")
			}
			oldID = transferAccountBindingID(stored.Filesystem)
			break
		}
	}
	selected := strings.TrimSpace(account.Home)
	account.Info = transferProjectPrefix + site.ID
	account.Filesystem = &transferFilesystem{}
	account.Home = r.TransferProjectDirectory(site)
	if selected != "" && !strings.EqualFold(filepath.Clean(selected), account.Home) {
		binding, err := r.selectedTransferDirectory(site, selected, accounts, account.Username)
		if err != nil {
			return err
		}
		port, err := r.transferFilesystemPort(ctx, o, true)
		if err != nil {
			return err
		}
		// The SFTPGo HTTP backend uses home_dir only for local transfer buffers.
		account.Home = r.transferDir("buffers", strings.ToLower(account.Username))
		if err := os.MkdirAll(account.Home, 0700); err != nil {
			return err
		}
		account.Filesystem, _, err = r.createTransferBinding(port, binding)
		if err != nil {
			return err
		}
	} else if err := os.MkdirAll(account.Home, 0700); err != nil {
		return err
	}
	if update {
		err = r.transferRequest(ctx, o.AdminPort, http.MethodPut, "users/"+account.Username+"?disconnect=1", token, account, nil)
	} else {
		err = r.transferRequest(ctx, o.AdminPort, http.MethodPost, "users", token, account, nil)
	}
	if err == nil && oldID != "" {
		if removeErr := os.Remove(r.transferBindingPath(oldID)); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			r.Log("Could not remove previous upload directory binding: " + removeErr.Error())
		}
	}
	return err
}
