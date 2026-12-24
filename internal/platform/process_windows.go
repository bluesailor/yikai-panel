//go:build windows

// Package platform contains the small Windows-specific process boundary.
package platform

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var queryImage = kernel.NewProc("QueryFullProcessImageNameW")
var createMutex = kernel.NewProc("CreateMutexW")
var getTCP = syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

func Configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// Identity returns .NET UTC ticks and the full executable path, matching OwnedProcess.
func Identity(pid int) (int64, string, error) {
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid))
	if err != nil {
		return 0, "", err
	}
	defer syscall.CloseHandle(h)
	var created, exited, k, u syscall.Filetime
	if err = syscall.GetProcessTimes(h, &created, &exited, &k, &u); err != nil {
		return 0, "", err
	}
	var code uint32
	if err = syscall.GetExitCodeProcess(h, &code); err != nil || code != 259 {
		return 0, "", fmt.Errorf("PID %d is not running", pid)
	}
	b := make([]uint16, 32768)
	n := uint32(len(b))
	ok, _, e := queryImage.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	if ok == 0 {
		return 0, "", e
	}
	ticks := (int64(created.HighDateTime)<<32 | int64(created.LowDateTime)) + 504911232000000000
	return ticks, syscall.UTF16ToString(b[:n]), nil
}
func SameProcess(pid int, ticks int64, path string) bool {
	t, p, err := Identity(pid)
	return err == nil && t == ticks && strings.EqualFold(filepath.Clean(p), filepath.Clean(path))
}

func ParentPID(pid int) int {
	found := 0
	eachProcess(func(child, parent int) bool {
		if child == pid {
			found = parent
			return false
		}
		return true
	})
	return found
}

// Parents maps every process to its parent, from one process snapshot.
func Parents() map[int]int {
	out := map[int]int{}
	eachProcess(func(child, parent int) bool {
		out[child] = parent
		return true
	})
	return out
}

func Children(pid int) []int {
	var out []int
	eachProcess(func(child, parent int) bool {
		if parent == pid {
			out = append(out, child)
		}
		return true
	})
	return out
}

// eachProcess visits one process snapshot until visit returns false.
func eachProcess(visit func(child, parent int) bool) {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer syscall.CloseHandle(snapshot)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = syscall.Process32First(snapshot, &entry); err == nil; err = syscall.Process32Next(snapshot, &entry) {
		if !visit(int(entry.ProcessID), int(entry.ParentProcessID)) {
			return
		}
	}
}

// ListenerPID returns the process listening on a TCP port, or 0.
func ListenerPID(port int) int {
	found := 0
	eachListener(func(p, pid int) bool {
		if p == port {
			found = pid
		}
		return p != port
	})
	return found
}

// Listeners maps every listening TCP port to its process, from one look at
// the system tables. Each port has the same answer as ListenerPID.
func Listeners() map[int]int {
	out := map[int]int{}
	eachListener(func(port, pid int) bool {
		if _, ok := out[port]; !ok {
			out[port] = pid
		}
		return true
	})
	return out
}

// eachListener visits IPv4 listeners, then IPv6, until visit returns false.
// The port is stored in network byte order.
func eachListener(visit func(port, pid int) bool) {
	for _, family := range []uintptr{2, 23} {
		b := listenerTable(family)
		if len(b) < 4 {
			continue
		}
		count := *(*uint32)(unsafe.Pointer(&b[0]))
		stride, portOffset, pidOffset := 24, 8, 20
		if family == 23 {
			stride, portOffset, pidOffset = 56, 20, 52
		}
		for i := 0; i < int(count); i++ {
			offset := 4 + i*stride
			if offset+stride > len(b) {
				break
			}
			port := int(b[offset+portOffset])<<8 | int(b[offset+portOffset+1])
			if !visit(port, int(*(*uint32)(unsafe.Pointer(&b[offset+pidOffset])))) {
				return
			}
		}
	}
}

// listenerTable reads one address family. The table can grow between asking
// for its size and reading it; without another attempt a busy port would
// then look free.
func listenerTable(family uintptr) []byte {
	var size uint32
	getTCP.Call(0, uintptr(unsafe.Pointer(&size)), 0, family, 3, 0)
	for attempt := 0; attempt < 5 && size >= 4; attempt++ {
		b := make([]byte, size)
		result, _, _ := getTCP.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&size)), 0, family, 3, 0)
		if result == 0 {
			return b
		}
		if syscall.Errno(result) != syscall.ERROR_INSUFFICIENT_BUFFER {
			break
		}
	}
	return nil
}
func DescribePID(pid int) string {
	_, p, err := Identity(pid)
	if err != nil {
		return fmt.Sprintf("PID %d", pid)
	}
	return fmt.Sprintf("%s (PID %d)", filepath.Base(p), pid)
}

// Lock excludes the C# FileShare.None operation lock too.
func Lock(root string) (func(), error) {
	path := filepath.Join(root, "temp", "panel-operation.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, fmt.Errorf("another panel operation is running: %w", err)
	}
	return func() { syscall.CloseHandle(h) }, nil
}
func Instance(root string) (func(), bool, error) {
	name, e := syscall.UTF16PtrFromString("YikaiLocal-" + instanceKey(root))
	if e != nil {
		return nil, false, e
	}
	h, _, err := createMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return nil, false, err
	}
	first := err != syscall.ERROR_ALREADY_EXISTS
	if !first {
		// The event name is shared with the C# panel, so either version can
		// bring an existing instance forward without starting a second GUI.
		event, _ := syscall.UTF16PtrFromString("YikaiLocal-Show-" + instanceKey(root))
		handle, _, _ := kernel.NewProc("OpenEventW").Call(2, 0, uintptr(unsafe.Pointer(event)))
		if handle != 0 {
			kernel.NewProc("SetEvent").Call(handle)
			syscall.CloseHandle(syscall.Handle(handle))
		}
	}
	return func() { syscall.CloseHandle(syscall.Handle(h)) }, first, nil
}

func instanceKey(root string) string {
	full, _ := filepath.Abs(root)
	hash := sha256.Sum256([]byte(strings.TrimRight(full, `\/`)))
	return fmt.Sprintf("%X", hash[:8])
}

// WatchInstanceShow watches the legacy auto-reset event. Closing the watcher
// joins its goroutine before releasing the handle; callbacks must not block.
func WatchInstanceShow(root string, show func()) (func(), error) {
	name, e := syscall.UTF16PtrFromString("YikaiLocal-Show-" + instanceKey(root))
	if e != nil {
		return nil, e
	}
	h, _, e := kernel.NewProc("CreateEventW").Call(0, 0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return nil, e
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			result, err := syscall.WaitForSingleObject(syscall.Handle(h), 100)
			if err != nil {
				return
			}
			if result == syscall.WAIT_OBJECT_0 {
				show()
			}
		}
	}()
	return func() { close(stop); <-done; syscall.CloseHandle(syscall.Handle(h)) }, nil
}
func Open(path string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	file, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	result, _, e := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf("open: %v", e)
	}
	return nil
}

func SignalDatabaseShutdown(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid MySQL process")
	}
	for _, name := range []string{fmt.Sprintf("mysqld%d_shutdown", pid), fmt.Sprintf("MySQLShutdown%d", pid)} {
		text, _ := syscall.UTF16PtrFromString(name)
		handle, _, _ := kernel.NewProc("OpenEventW").Call(2, 0, uintptr(unsafe.Pointer(text)))
		if handle == 0 {
			continue
		}
		ok, _, err := kernel.NewProc("SetEvent").Call(handle)
		syscall.CloseHandle(syscall.Handle(handle))
		if ok != 0 {
			return nil
		}
		return err
	}
	return fmt.Errorf("cannot request a clean MySQL shutdown; stop this instance and retry")
}

// ProcessInfo identifies one running process by PID, creation time and image.
type ProcessInfo struct {
	Pid     int
	Started int64
	Path    string
}

// ProcessesUnder lists running processes whose executable lives below dir.
// It is used to prove that an installation holds no file locks; it never
// matches by executable name alone.
func ProcessesUnder(dir string) []ProcessInfo {
	full, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	prefix := strings.ToLower(strings.TrimRight(filepath.Clean(full), `\`)) + `\`
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snapshot)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	out := []ProcessInfo{}
	if syscall.Process32First(snapshot, &entry) != nil {
		return out
	}
	for {
		pid := int(entry.ProcessID)
		if started, path, e := Identity(pid); e == nil && strings.HasPrefix(strings.ToLower(filepath.Clean(path)), prefix) {
			out = append(out, ProcessInfo{pid, started, path})
		}
		if syscall.Process32Next(snapshot, &entry) != nil {
			break
		}
	}
	return out
}

// Terminate ends exactly the identified process. A recycled PID is refused.
func Terminate(p ProcessInfo) error {
	if !SameProcess(p.Pid, p.Started, p.Path) {
		return nil
	}
	h, err := syscall.OpenProcess(0x0001|0x00100000, false, uint32(p.Pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	if !SameProcess(p.Pid, p.Started, p.Path) {
		return nil
	}
	if err = syscall.TerminateProcess(h, 1); err != nil {
		return err
	}
	_, _ = syscall.WaitForSingleObject(h, 15000)
	return nil
}

var versionDLL = syscall.NewLazyDLL("version.dll")

// FileVersion reads the fixed four-part file version of an executable and
// returns its first three parts ("0.9.3"), or "" when it has none.
func FileVersion(path string) string {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	size, _, _ := versionDLL.NewProc("GetFileVersionInfoSizeW").Call(uintptr(unsafe.Pointer(name)), 0)
	if size == 0 {
		return ""
	}
	data := make([]byte, size)
	if ok, _, _ := versionDLL.NewProc("GetFileVersionInfoW").Call(uintptr(unsafe.Pointer(name)), 0, size, uintptr(unsafe.Pointer(&data[0]))); ok == 0 {
		return ""
	}
	sub, _ := syscall.UTF16PtrFromString(`\`)
	var block unsafe.Pointer
	var length uint32
	if ok, _, _ := versionDLL.NewProc("VerQueryValueW").Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(sub)), uintptr(unsafe.Pointer(&block)), uintptr(unsafe.Pointer(&length))); ok == 0 || length < 16 {
		return ""
	}
	fixed := (*[4]uint32)(block)
	if fixed[0] != 0xFEEF04BD {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", fixed[2]>>16, fixed[2]&0xffff, fixed[3]>>16)
}

// FreeBytes reports the space available to the caller on the volume of path.
func FreeBytes(path string) int64 {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	var free uint64
	if ok, _, _ := kernel.NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&free)), 0, 0); ok == 0 {
		return 0
	}
	return int64(free)
}

// StartDetached launches a GUI program that outlives the caller.
func StartDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
