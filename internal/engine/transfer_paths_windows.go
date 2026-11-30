//go:build windows

package engine

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/settings"
	"golang.org/x/sys/windows"
)

const transferFilesystemService = "transfer-filesystem"
const transferFilesystemProvider = 6
const transferProjectPrefix = "yikai-panel-project:"

var transferBindingID = regexp.MustCompile(`^[a-f0-9]{32}$`)

type transferFilesystem struct {
	Provider int                 `json:"provider"`
	HTTP     *transferHTTPConfig `json:"httpconfig,omitempty"`
}

type transferHTTPConfig struct {
	Endpoint string             `json:"endpoint"`
	APIKey   *transferAPISecret `json:"api_key,omitempty"`
}

type transferAPISecret struct {
	Status  string `json:"status"`
	Payload string `json:"payload"`
}

type transferDirectoryBinding struct {
	Directory string `json:"directory"`
	Volume    uint32 `json:"volume"`
	FileIndex uint64 `json:"fileIndex"`
}

func directoryBinding(root *os.Root) (transferDirectoryBinding, error) {
	dir, err := root.Open(".")
	if err != nil {
		return transferDirectoryBinding{}, err
	}
	defer dir.Close()
	handle := windows.Handle(dir.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return transferDirectoryBinding{}, err
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(handle, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return transferDirectoryBinding{}, err
	}
	if n >= uint32(len(buf)) {
		return transferDirectoryBinding{}, errors.New("upload folder path is too long")
	}
	path := strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`)
	if !localTransferDirectory(path) {
		return transferDirectoryBinding{}, errors.New("choose a folder on a local drive")
	}
	return transferDirectoryBinding{path, info.VolumeSerialNumber, uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)}, nil
}

func localTransferDirectory(path string) bool {
	volume := filepath.VolumeName(path)
	return len(volume) == 2 && volume[1] == ':' && filepath.IsAbs(path) &&
		len(filepath.Clean(path)) > len(volume)+1 && !strings.ContainsAny(path[len(volume):], ":\x00\r\n")
}

func pathIncludes(parent, child string) bool {
	rel, err := filepath.Rel(strings.ToLower(parent), strings.ToLower(child))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, `..\`) && !filepath.IsAbs(rel)
}

func pathsOverlap(left, right string) bool {
	return pathIncludes(left, right) || pathIncludes(right, left)
}

func (r *Runtime) selectedTransferDirectory(site *settings.Site, selected string, accounts []TransferAccount, username string) (transferDirectoryBinding, error) {
	if !localTransferDirectory(selected) {
		return transferDirectoryBinding{}, errors.New("choose an absolute upload folder on a local drive")
	}
	root, err := os.OpenRoot(selected)
	if err != nil {
		return transferDirectoryBinding{}, fmt.Errorf("open upload folder: %w", err)
	}
	defer root.Close()
	binding, err := directoryBinding(root)
	if err != nil {
		return transferDirectoryBinding{}, err
	}
	for _, name := range []string{"config", "soft", "data", "logs", "temp", "backups", "packages"} {
		path := r.Path(name)
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		if pathsOverlap(path, binding.Directory) {
			return transferDirectoryBinding{}, errors.New("upload folder overlaps the panel's configuration, components, or data")
		}
	}
	for _, other := range r.Settings.Sites {
		path := other.Directory
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		if pathsOverlap(path, binding.Directory) && (site.ID != other.ID || !pathIncludes(path, binding.Directory)) {
			return transferDirectoryBinding{}, fmt.Errorf("upload folder overlaps website files outside project %s", site.Domain)
		}
	}
	for _, account := range accounts {
		if account.Home != "" && !strings.EqualFold(account.Username, username) && account.Project != site.ID && pathsOverlap(account.Home, binding.Directory) {
			return transferDirectoryBinding{}, errors.New("upload folder overlaps another project's transfer folder")
		}
	}
	return binding, nil
}

func transferBindingKey(secret, id string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = io.WriteString(mac, "filesystem:"+id)
	return hex.EncodeToString(mac.Sum(nil))
}

func transferAccountBindingID(fs *transferFilesystem) string {
	if fs == nil || fs.Provider != transferFilesystemProvider || fs.HTTP == nil {
		return ""
	}
	id := filepath.Base(fs.HTTP.Endpoint)
	if !transferBindingID.MatchString(id) {
		return ""
	}
	return id
}

func (r *Runtime) transferBindingPath(id string) string { return r.transferDir("bindings", id+".json") }

func (r *Runtime) readTransferBinding(id string) (transferDirectoryBinding, error) {
	b, err := os.ReadFile(r.transferBindingPath(id))
	if err != nil {
		return transferDirectoryBinding{}, err
	}
	var binding transferDirectoryBinding
	err = json.Unmarshal(b, &binding)
	return binding, err
}

func (r *Runtime) savedTransferFilesystemPort() (int, error) {
	data, err := os.ReadFile(r.transferDir("filesystem-port"))
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("invalid local file transfer backend port")
	}
	return port, nil
}

func (r *Runtime) transferFilesystemPort(ctx context.Context, options TransferOptions, create bool) (int, error) {
	port, err := r.savedTransferFilesystemPort()
	if err != nil {
		return 0, err
	}
	firstUse := port == 0
	if firstUse && !create {
		return 0, nil
	}
	reserved := make(map[int]bool)
	for _, p := range options.listenerPorts() {
		reserved[p] = true
	}
	if options.FTP || options.FTPS {
		for p := options.PassiveStart; p <= options.PassiveEnd; p++ {
			reserved[p] = true
		}
	}
	if firstUse {
		port, err = freePort(18786, reserved)
		if err != nil {
			return 0, err
		}
	} else if reserved[port] {
		return 0, fmt.Errorf("port %d is reserved by the local upload backend", port)
	}
	if !r.ServiceListening(transferFilesystemService, port) {
		if r.Alive(transferFilesystemService) {
			return 0, errors.New("local file transfer backend is not listening")
		}
		exe := r.Path("soft", "panel", "YikaiPanel-Go.exe")
		if err := r.start(transferFilesystemService, exe, "--root", r.Settings.Root, "--transfer-filesystem", strconv.Itoa(port)); err != nil {
			return 0, err
		}
		if err := r.waitPort(ctx, transferFilesystemService, port); err != nil {
			return 0, errors.Join(err, r.stopProcess(context.Background(), transferFilesystemService))
		}
	}
	if firstUse {
		if err := settings.AtomicWrite(r.transferDir("filesystem-port"), []byte(strconv.Itoa(port)), 0600); err != nil {
			return 0, errors.Join(err, r.stopProcess(context.Background(), transferFilesystemService))
		}
	}
	return port, nil
}

func (r *Runtime) createTransferBinding(port int, binding transferDirectoryBinding) (*transferFilesystem, string, error) {
	secret, err := r.transferSecret(false)
	if err != nil {
		return nil, "", err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, "", err
	}
	id := hex.EncodeToString(random[:])
	data, err := json.Marshal(binding)
	if err != nil {
		return nil, "", err
	}
	if err := settings.AtomicWrite(r.transferBindingPath(id), data, 0600); err != nil {
		return nil, "", err
	}
	return &transferFilesystem{Provider: transferFilesystemProvider, HTTP: &transferHTTPConfig{
		Endpoint: fmt.Sprintf("http://127.0.0.1:%d/files/%s", port, id),
		APIKey:   &transferAPISecret{Status: "Plain", Payload: transferBindingKey(secret, id)},
	}}, id, nil
}

// RunTransferFilesystem is the loopback-only companion for accounts whose
// upload directory is outside the existing managed transfer roots.
func (r *Runtime) RunTransferFilesystem(port int) error {
	if port < 1 || port > 65535 {
		return errors.New("invalid local file transfer backend port")
	}
	secret, err := r.transferSecret(false)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer listener.Close()
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path, matched := strings.CutPrefix(req.URL.Path, "/files/")
		id, _, _ := strings.Cut(path, "/")
		if !matched || !transferBindingID.MatchString(id) || !hmac.Equal([]byte(req.Header.Get("X-API-KEY")), []byte(transferBindingKey(secret, id))) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		binding, err := r.readTransferBinding(id)
		if err != nil {
			http.Error(w, "upload folder unavailable", http.StatusForbidden)
			return
		}
		root, err := os.OpenRoot(binding.Directory)
		if err != nil {
			http.Error(w, "upload folder unavailable", http.StatusForbidden)
			return
		}
		defer root.Close()
		current, err := directoryBinding(root)
		if err != nil || current.Volume != binding.Volume || current.FileIndex != binding.FileIndex {
			http.Error(w, "upload folder changed", http.StatusForbidden)
			return
		}
		http.StripPrefix("/files/"+id, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			serveTransferFiles(w, req, root)
		})).ServeHTTP(w, req)
	})}
	return server.Serve(listener)
}
