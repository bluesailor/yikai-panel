//go:build windows

package desktop

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/bluesailor/yikai-panel/internal/engine"
	"github.com/bluesailor/yikai-panel/internal/settings"
	"github.com/bluesailor/yikai-panel/internal/version"
	"github.com/lxn/walk"
)

// useManifest gives the test thread the panel's own manifest. A test binary
// has none, and Walk cannot create a window without Common Controls 6.
func useManifest(t *testing.T) func() {
	t.Helper()
	path, err := syscall.UTF16PtrFromString(`..\..\cmd\yikai-panel\app.manifest`)
	if err != nil {
		t.Fatal(err)
	}
	context := struct {
		size, flags            uint32
		source                 *uint16
		architecture, language uint16
		directory, resource    *uint16
		application            *uint16
		module                 uintptr
	}{source: path}
	context.size = uint32(unsafe.Sizeof(context))
	kernel := syscall.NewLazyDLL("kernel32.dll")
	handle, _, err := kernel.NewProc("CreateActCtxW").Call(uintptr(unsafe.Pointer(&context)))
	if handle == ^uintptr(0) {
		t.Fatal("load app.manifest:", err)
	}
	var cookie uintptr
	if ok, _, err := kernel.NewProc("ActivateActCtx").Call(handle, uintptr(unsafe.Pointer(&cookie))); ok == 0 {
		t.Fatal("activate app.manifest:", err)
	}
	return func() {
		kernel.NewProc("DeactivateActCtx").Call(0, cookie)
		kernel.NewProc("ReleaseActCtx").Call(handle)
	}
}

// The window and the tray icon show the release number from the start and
// after every language change. The window is created but never shown.
func TestTitleShowsReleaseVersion(t *testing.T) {
	titles := map[string]string{
		"zh": "易开面板 · Go " + version.Number,
		"en": "Yikai Panel · Go " + version.Number,
		"ja": "Yikai Panel · Go " + version.Number,
	}
	for _, start := range []string{"zh", "en", "ja"} {
		t.Run(start, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer useManifest(t)()
			s := settings.Defaults(t.TempDir())
			s.Language = start
			a := &app{s: s, r: engine.New(s)}
			var language *walk.ComboBox
			if err := a.shell(&language).Create(); err != nil {
				t.Fatal(err)
			}
			defer a.window.Dispose()
			disposeTray, err := a.installTray()
			if err == nil {
				defer disposeTray()
			} else {
				// Expected only where no taskbar is running.
				t.Log("tray title not checked:", err)
			}
			check := func(when, want string) {
				t.Helper()
				if got := a.window.Title(); got != want {
					t.Errorf("%s: window title %q, want %q", when, got, want)
				}
				if a.tray != nil {
					if got := a.tray.ToolTip(); got != want {
						t.Errorf("%s: tray title %q, want %q", when, got, want)
					}
				}
			}
			check("startup", titles[start])
			for _, next := range []string{"en", "ja", "zh"} {
				s.Language = next
				a.applyLanguage()
				check(start+" to "+next, titles[next])
			}
		})
	}
}
