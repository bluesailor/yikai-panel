package engine

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/bluesailor/yikai-panel/internal/settings"
	"golang.org/x/sys/windows"
)

const projectManifest = "project.json"
const projectSQL = "database.sql"
const projectSQLite = "storage/database.sqlite"

type projectSnapshot struct {
	Version   int           `json:"version"`
	Site      settings.Site `json:"site"`
	Charset   string        `json:"charset,omitempty"`
	Collation string        `json:"collation,omitempty"`
	SQLite    bool          `json:"sqlite,omitempty"`
}

type ProjectRestore struct {
	Site         *settings.Site
	ManualConfig bool
}

// Archive names must also be safe on Windows, including on case-insensitive
// volumes. Reject alternate streams, device names and normalized aliases.
func safeProjectPath(name string) bool {
	if !fs.ValidPath(name) || name == "." || !filepath.IsLocal(filepath.FromSlash(name)) ||
		strings.ContainsAny(name, `\:<>"|?*`) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.TrimRight(part, ". ") != part {
			return false
		}
		stem, _, _ := strings.Cut(strings.ToUpper(part), ".")
		stem = strings.TrimRight(stem, " ")
		if settings.OneOf(stem, "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$") {
			return false
		}
		if (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) &&
			strings.Contains("0123456789¹²³", stem[3:]) && len([]rune(stem[3:])) == 1 {
			return false
		}
		for _, ch := range part {
			if ch < 32 {
				return false
			}
		}
	}
	return true
}

func noProjectLink(file string) error {
	name, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	flags, err := windows.GetFileAttributes(name)
	if err != nil {
		return err
	}
	if flags&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("project path contains a link or junction: %s", file)
	}
	return nil
}

func moveProjectFile(source, target string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH)
}

func copyProjectData(ctx context.Context, dst io.Writer, src io.Reader) error {
	buf := make([]byte, 128*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		size, readErr := src.Read(buf)
		if size != 0 {
			if _, err := dst.Write(buf[:size]); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func addProjectFile(ctx context.Context, archive *zip.Writer, name string, root *os.Root, relative string) error {
	file, err := root.Open(relative)
	if err != nil {
		return err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() {
		return fmt.Errorf("cannot back up non-regular file: %s", name)
	}
	entry, err := archive.Create(name)
	if err != nil {
		return err
	}
	if err = copyProjectData(ctx, entry, file); err != nil {
		return err
	}
	after, err := file.Stat()
	if err != nil {
		return err
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("file changed during backup: %s", name)
	}
	return nil
}

func (r *Runtime) BackupProject(ctx context.Context, site *settings.Site, destination string) error {
	destination, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if err = noProjectLink(site.Directory); err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return err
	}
	destination = filepath.Join(parent, filepath.Base(destination))
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return errors.New("backup destination already exists or is inaccessible")
	}
	source, err := filepath.EvalSymlinks(site.Directory)
	if err != nil {
		return err
	}
	for _, project := range r.Settings.Sites {
		projectPath, err := filepath.EvalSymlinks(project.Directory)
		if err == nil && pathIncludes(projectPath, destination) {
			return errors.New("save the backup outside project folders")
		}
	}
	if pathIncludes(source, destination) {
		return errors.New("save the backup outside its source project")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	work, err := os.MkdirTemp(parent, ".yikai-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	workRoot, err := os.OpenRoot(work)
	if err != nil {
		return err
	}
	defer workRoot.Close()
	snapshot := projectSnapshot{Version: 1, Site: *site}
	snapshot.Site.DatabaseUser, snapshot.Site.DatabasePassword = nil, nil
	if err = r.snapshotProjectDatabase(ctx, &snapshot, work, source); err != nil {
		return err
	}
	output := filepath.Join(work, "backup.zip")
	file, err := os.Create(output)
	if err != nil {
		return err
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	manifest, err := archive.Create(projectManifest)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(manifest).Encode(snapshot); err != nil {
		return err
	}
	if settings.OneOf(site.Database, "mysql57", "mysql80") {
		if err = addProjectFile(ctx, archive, projectSQL, workRoot, projectSQL); err != nil {
			return err
		}
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || name == "." {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !safeProjectPath(name) {
			return fmt.Errorf("cannot archive Windows path: %s", name)
		}
		if err := noProjectLink(filepath.Join(source, filepath.FromSlash(name))); err != nil {
			return err
		}
		if entry.IsDir() {
			_, err := archive.Create("files/" + name + "/")
			return err
		}
		if site.Database == "sqlite" && settings.OneOf(strings.ToLower(name), projectSQLite, projectSQLite+"-wal", projectSQLite+"-shm", projectSQLite+"-journal") {
			return nil
		}
		return addProjectFile(ctx, archive, "files/"+name, root, filepath.FromSlash(name))
	})
	if err != nil {
		return err
	}
	if snapshot.SQLite {
		if err = addProjectFile(ctx, archive, "files/"+projectSQLite, workRoot, "sqlite.db"); err != nil {
			return err
		}
	}
	if err = archive.Close(); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return moveProjectFile(output, destination)
}

func unpackProject(ctx context.Context, archive *zip.ReadCloser, stage *os.Root) (projectSnapshot, error) {
	var snapshot projectSnapshot
	seen := map[string]bool{}
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		key := strings.ToLower(name)
		if !safeProjectPath(name) || seen[key] {
			return snapshot, fmt.Errorf("invalid or duplicate entry: %s", file.Name)
		}
		seen[key] = true
		mode := file.Mode()
		if key == projectManifest {
			if name != projectManifest || !mode.IsRegular() || file.UncompressedSize64 > 1<<20 {
				return snapshot, errors.New("invalid project manifest")
			}
			input, err := file.Open()
			if err != nil {
				return snapshot, err
			}
			data, err := io.ReadAll(io.LimitReader(input, (1<<20)+1))
			input.Close()
			if err != nil {
				return snapshot, err
			}
			if err = json.Unmarshal(data, &snapshot); err != nil {
				return snapshot, err
			}
			continue
		}
		if name != projectSQL && !strings.HasPrefix(name, "files/") {
			return snapshot, fmt.Errorf("unexpected archive entry: %s", name)
		}
		if mode.IsDir() && name != projectSQL {
			if err := stage.MkdirAll(filepath.FromSlash(name), 0700); err != nil {
				return snapshot, err
			}
			continue
		}
		if !mode.IsRegular() {
			return snapshot, fmt.Errorf("unsupported archive entry: %s", name)
		}
		if err := stage.MkdirAll(filepath.FromSlash(path.Dir(name)), 0700); err != nil {
			return snapshot, err
		}
		input, err := file.Open()
		if err != nil {
			return snapshot, err
		}
		output, err := stage.OpenFile(filepath.FromSlash(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			err = errors.Join(copyProjectData(ctx, output, input), output.Close())
		}
		input.Close()
		if err != nil {
			return snapshot, err
		}
	}
	s := snapshot.Site
	if snapshot.Version != 1 || !settings.ValidDomain(s.Domain) ||
		(s.UsesPHP() && !settings.ValidPHP(s.PHP)) || !settings.OneOf(s.Database, "none", "sqlite", "mysql57", "mysql80") ||
		(!s.UsesPHP() && s.Database != "none") ||
		seen[projectSQL] != settings.OneOf(s.Database, "mysql57", "mysql80") ||
		(s.Database == "sqlite" && (!snapshot.SQLite || !seen["files/"+projectSQLite])) {
		return snapshot, errors.New("incomplete or unsupported project backup")
	}
	return snapshot, nil
}

func (r *Runtime) RestoreProject(ctx context.Context, archivePath, name string) (_ ProjectRestore, resultErr error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !strings.Contains(name, ".") {
		name += ".localhost"
	}
	if !settings.ValidDomain(name) {
		return ProjectRestore{}, errors.New("enter a new domain such as restored.localhost")
	}
	if _, err := r.Settings.Find(name); err == nil {
		return ProjectRestore{}, errors.New("project already registered")
	}
	directory := r.Path("wwwroot", name)
	for _, site := range r.Settings.Sites {
		if pathsOverlap(site.Directory, directory) {
			return ProjectRestore{}, errors.New("restore folder overlaps an existing project")
		}
	}
	if _, err := os.Lstat(directory); !errors.Is(err, os.ErrNotExist) {
		return ProjectRestore{}, errors.New("restore folder already exists or is inaccessible")
	}
	parent := filepath.Dir(directory)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return ProjectRestore{}, err
	}
	physicalParent, err := filepath.EvalSymlinks(parent)
	if err != nil || !strings.EqualFold(physicalParent, parent) {
		return ProjectRestore{}, errors.New("restore root must be a real local folder")
	}
	work, err := os.MkdirTemp(parent, ".yikai-restore-")
	if err != nil {
		return ProjectRestore{}, err
	}
	defer os.RemoveAll(work)
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return ProjectRestore{}, err
	}
	defer archive.Close()
	stage, err := os.OpenRoot(work)
	if err != nil {
		return ProjectRestore{}, err
	}
	snapshot, err := unpackProject(ctx, archive, stage)
	stage.Close()
	if err != nil {
		return ProjectRestore{}, err
	}
	if strings.EqualFold(snapshot.Site.Domain, name) {
		return ProjectRestore{}, errors.New("restore requires a different domain")
	}
	if snapshot.Site.UsesPHP() && !settings.Exists(r.Path("soft", "php", snapshot.Site.PHP, "php-cgi.exe")) {
		return ProjectRestore{}, fmt.Errorf("install PHP %s before restoring", snapshot.Site.PHP)
	}
	files := filepath.Join(work, "files")
	if err = os.MkdirAll(files, 0700); err != nil {
		return ProjectRestore{}, err
	}
	site := snapshot.Site
	// Start only after the owner has reviewed application-specific connections.
	site.Domain, site.Directory, site.Enabled = name, directory, false
	site.ID = "restored_" + strings.ToLower(rand.Text())
	site.Title, site.Starred = "", false
	site.HTTPS, site.HTTPSPort, site.CertificateSource, site.PortPinned = false, 0, "auto", false
	site.FastCGIPort = 9085 + len(r.Settings.Sites)
	site.DatabaseName = settings.DatabaseName(site.ID)
	site.DatabaseUser, site.DatabasePassword = nil, nil
	site.Extra = nil
	reserved := map[int]bool{r.Settings.SharedHTTPPort: true, r.Settings.DBManagerPort: true, r.Settings.DBFastCGIPort: true, r.Settings.MySQL57Port: true, r.Settings.MySQL80Port: true}
	for _, existing := range r.Settings.Sites {
		reserved[existing.HTTPPort], reserved[existing.HTTPSPort] = true, true
	}
	for _, ports := range r.Settings.PHPPools {
		for _, port := range ports {
			reserved[port] = true
		}
	}
	for port := 8081; port <= 65535; port++ {
		if !reserved[port] && checkPortFree(port) == nil {
			site.HTTPPort = port
			break
		}
		if port == 65535 {
			return ProjectRestore{}, errors.New("no free HTTP port for the restored project")
		}
	}
	cleanup, manual, err := r.restoreProjectDatabase(ctx, snapshot, &site, work)
	if cleanup != nil {
		defer func() {
			if resultErr != nil {
				resultErr = errors.Join(resultErr, cleanup())
			}
		}()
	}
	if err != nil {
		return ProjectRestore{}, err
	}
	if err = ctx.Err(); err != nil {
		return ProjectRestore{}, err
	}
	if err = moveProjectFile(files, directory); err != nil {
		return ProjectRestore{}, err
	}
	r.Settings.Sites = append(r.Settings.Sites, &site)
	if err = r.Settings.Save(); err != nil {
		r.Settings.Sites = r.Settings.Sites[:len(r.Settings.Sites)-1]
		return ProjectRestore{}, errors.Join(err, os.RemoveAll(directory))
	}
	return ProjectRestore{Site: &site, ManualConfig: manual}, nil
}
