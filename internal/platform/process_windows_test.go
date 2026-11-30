//go:build windows

package platform

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProcessIdentity(t *testing.T) {
	ticks, path, e := Identity(os.Getpid())
	if e != nil {
		t.Fatal(e)
	}
	if !SameProcess(os.Getpid(), ticks, path) {
		t.Fatal("own process not recognized")
	}
	if SameProcess(os.Getpid(), ticks+1, path) || SameProcess(os.Getpid(), ticks, filepath.Join(t.TempDir(), "wrong.exe")) {
		t.Fatal("PID reuse/path mismatch accepted")
	}
}

func TestDuplicateInstanceSignalsExistingPanel(t *testing.T) {
	root := t.TempDir()
	closeFirst, first, err := Instance(root)
	if err != nil || !first {
		t.Fatal("first instance", err)
	}
	defer closeFirst()
	shown := make(chan struct{}, 1)
	stop, err := WatchInstanceShow(root, func() { shown <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	closeSecond, second, err := Instance(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeSecond()
	if second {
		t.Fatal("duplicate instance accepted")
	}
	select {
	case <-shown:
	case <-time.After(2 * time.Second):
		t.Fatal("existing panel was not signaled")
	}
	otherClose, otherFirst, err := Instance(t.TempDir())
	if err != nil || !otherFirst {
		t.Fatal("separate installation must remain independent", err)
	}
	otherClose()
}
func TestListenerPID(t *testing.T) {
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	if got := ListenerPID(listener.Addr().(*net.TCPAddr).Port); got != os.Getpid() {
		t.Fatalf("listener PID=%d wanted %d", got, os.Getpid())
	}
}
func TestOperationLock(t *testing.T) {
	root := t.TempDir()
	unlock, e := Lock(root)
	if e != nil {
		t.Fatal(e)
	}
	if other, e := Lock(root); e == nil {
		other()
		t.Fatal("second lock accepted")
	}
	unlock()
	again, e := Lock(root)
	if e != nil {
		t.Fatal(e)
	}
	again()
}
