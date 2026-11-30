//go:build windows

package engine

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

type transferFileInfo struct {
	Name         string      `json:"name"`
	Size         int64       `json:"size"`
	Mode         fs.FileMode `json:"mode"`
	LastModified time.Time   `json:"last_modified"`
	Mime         string      `json:"mime,omitempty"`
}

var errTransferFileArgument = errors.New("invalid file operation argument")

func serveTransferFiles(w http.ResponseWriter, req *http.Request, root *os.Root) {
	// SFTPGo escapes the whole virtual path as one URL segment. URL.Path has
	// already decoded it, so the remainder after the operation is the name.
	operation, virtualName, ok := strings.Cut(strings.TrimPrefix(req.URL.Path, "/"), "/")
	if !ok || virtualName == "" {
		http.NotFound(w, req)
		return
	}
	name, err := localTransferName(virtualName)
	if err == nil {
		err = transferFileOperation(w, req, root, operation, name)
	}
	if err != nil {
		status := transferFileErrorStatus(err)
		http.Error(w, http.StatusText(status), status)
	}
}

func localTransferName(name string) (string, error) {
	name = strings.TrimPrefix(name, "/")
	if name == "" || name == "." {
		return ".", nil
	}
	// Reject Windows stream names and aliases, and accept only portable
	// slash-based paths before the handle-relative filesystem call.
	if strings.ContainsAny(name, "\\:") {
		return "", fs.ErrPermission
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return "", fs.ErrPermission
		}
	}
	name, err := filepath.Localize(name)
	if err != nil {
		return "", fs.ErrPermission
	}
	return name, nil
}

func transferFileOperation(w http.ResponseWriter, req *http.Request, root *os.Root, operation, name string) error {
	query := req.URL.Query()
	if name == "." && req.Method != http.MethodGet {
		return fs.ErrPermission
	}
	switch req.Method + " " + operation {
	case "GET stat", "GET mimetype":
		info, err := root.Stat(name)
		if err != nil {
			return err
		}
		return writeTransferJSON(w, transferFileMetadata(info))
	case "GET readdir":
		return listTransferFiles(w, root, name)
	case "GET dirsize":
		return transferDirectorySize(w, root, name)
	case "GET open":
		offset, err := transferNumber(query.Get("offset"), 0, 64)
		if err != nil {
			return err
		}
		return readTransferFile(w, root, name, offset)
	case "POST create":
		flags, err := transferNumber(query.Get("flags"), int64(os.O_WRONLY|os.O_CREATE|os.O_TRUNC), 32)
		if err != nil {
			return err
		}
		err = writeTransferFile(root, name, int(flags), req.Body)
		if err == nil {
			w.WriteHeader(http.StatusCreated)
		}
		return err
	case "POST mkdir":
		return root.Mkdir(name, 0700)
	case "DELETE remove":
		return root.Remove(name)
	case "PATCH rename":
		target, err := localTransferName(query.Get("target"))
		if err != nil || target == "." {
			return fs.ErrPermission
		}
		return root.Rename(name, target)
	case "PATCH truncate":
		size, err := transferNumber(query.Get("size"), -1, 64)
		if err != nil {
			return err
		}
		f, _, err := openTransferFile(root, name, os.O_WRONLY)
		if err != nil {
			return err
		}
		return errors.Join(f.Truncate(size), f.Close())
	case "PATCH chtimes":
		return setTransferFileTimes(root, name, query.Get("access_time"), query.Get("modification_time"))
	default:
		// Filesystem statistics and permission-bit changes are optional.
		w.WriteHeader(http.StatusNotImplemented)
		return nil
	}
}

func transferNumber(value string, fallback int64, bits int) (int64, error) {
	num := fallback
	if value != "" {
		var err error
		num, err = strconv.ParseInt(value, 10, bits)
		if err != nil {
			return 0, errTransferFileArgument
		}
	}
	if num < 0 {
		return 0, errTransferFileArgument
	}
	return num, nil
}

func transferFileErrorStatus(err error) int {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return http.StatusNotFound
	case errors.Is(err, fs.ErrExist):
		return http.StatusConflict
	case errors.Is(err, fs.ErrPermission):
		return http.StatusForbidden
	case errors.Is(err, errTransferFileArgument):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func transferFileMetadata(info fs.FileInfo) transferFileInfo {
	return transferFileInfo{info.Name(), info.Size(), info.Mode(), info.ModTime(), mime.TypeByExtension(filepath.Ext(info.Name()))}
}

func writeTransferJSON(w http.ResponseWriter, payload any) error {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		panic(http.ErrAbortHandler)
	}
	return nil
}

func listTransferFiles(w http.ResponseWriter, root *os.Root, name string) error {
	folder, err := root.Open(name)
	if err != nil {
		return err
	}
	defer folder.Close()
	entries, err := folder.Readdir(-1)
	if err != nil {
		return err
	}
	items := make([]transferFileInfo, 0, len(entries))
	for _, item := range entries {
		items = append(items, transferFileMetadata(item))
	}
	return writeTransferJSON(w, items)
}

func transferDirectorySize(w http.ResponseWriter, root *os.Root, name string) error {
	var total struct {
		Files int   `json:"files"`
		Size  int64 `json:"size"`
	}
	err := fs.WalkDir(root.FS(), filepath.ToSlash(name), func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			total.Files++
			total.Size += info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}
	return writeTransferJSON(w, total)
}

func openTransferFile(root *os.Root, name string, flags int) (*os.File, int64, error) {
	// Check the opened file before truncating it. A Windows hard link is a
	// regular file and can alias a file outside the selected directory.
	f, err := root.OpenFile(name, flags&^os.O_TRUNC, 0600)
	if err != nil {
		return nil, 0, err
	}
	var info windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info)
	if err == nil && (info.NumberOfLinks != 1 || info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0) {
		err = fs.ErrPermission
	}
	if err == nil && flags&os.O_TRUNC != 0 {
		err = f.Truncate(0)
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow), nil
}

func readTransferFile(w http.ResponseWriter, root *os.Root, name string, offset int64) error {
	f, size, err := openTransferFile(root, name, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	length := max(0, size-offset)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	if _, err := io.CopyN(w, f, length); err != nil {
		panic(http.ErrAbortHandler)
	}
	return nil
}

func writeTransferFile(root *os.Root, name string, flags int, contents io.Reader) error {
	const allowedFlags = os.O_WRONLY | os.O_RDWR | os.O_APPEND | os.O_CREATE | os.O_EXCL | os.O_SYNC | os.O_TRUNC
	access := flags & (os.O_WRONLY | os.O_RDWR)
	if flags&^allowedFlags != 0 || access != os.O_WRONLY && access != os.O_RDWR {
		return errTransferFileArgument
	}
	f, _, err := openTransferFile(root, name, flags)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, contents)
	return errors.Join(err, f.Close())
}

func setTransferFileTimes(root *os.Root, name, access, modification string) error {
	atime, aErr := time.Parse(time.RFC3339, access)
	mtime, mErr := time.Parse(time.RFC3339, modification)
	atNano, mtNano := atime.UnixNano(), mtime.UnixNano()
	if aErr != nil || mErr != nil || !time.Unix(0, atNano).Equal(atime) || !time.Unix(0, mtNano).Equal(mtime) {
		return errTransferFileArgument
	}
	f, _, err := openTransferFile(root, name, os.O_WRONLY)
	if err != nil {
		return err
	}
	at := windows.NsecToFiletime(atNano)
	mt := windows.NsecToFiletime(mtNano)
	return errors.Join(windows.SetFileTime(windows.Handle(f.Fd()), nil, &at, &mt), f.Close())
}
