// Package engine implements the panel runtime independently of its desktop UI.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
)

type OwnedProcess struct {
	Key        string
	Pid        int
	Started    int64
	Executable string
}
type Runtime struct {
	Settings   *settings.Settings
	processes  map[string]OwnedProcess
	Progress   func(string)
	sharedPort int
}

func New(s *settings.Settings) *Runtime {
	return &Runtime{Settings: s, processes: map[string]OwnedProcess{}}
}
func (r *Runtime) Path(parts ...string) string {
	return filepath.Join(append([]string{r.Settings.Root}, parts...)...)
}
func (r *Runtime) Log(s string) {
	if r.Progress != nil {
		r.Progress(s)
	}
	_ = os.MkdirAll(r.Path("logs"), 0700)
	f, e := os.OpenFile(r.Path("logs", "panel-go.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e == nil {
		defer f.Close()
		fmt.Fprintln(f, time.Now().Format("2006-01-02 15:04:05"), s)
	}
}
func (r *Runtime) Adopt() error {
	b, err := os.ReadFile(r.Path("temp", "panel-processes.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var entries []OwnedProcess
	if err = json.Unmarshal(b, &entries); err != nil {
		return err
	}
	r.processes = map[string]OwnedProcess{}
	for _, p := range entries {
		// Only executables under this installation can be adopted, even if state was edited.
		rel, e := filepath.Rel(r.Path("soft"), p.Executable)
		if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
			continue
		}
		if platform.SameProcess(p.Pid, p.Started, p.Executable) {
			r.processes[p.Key] = p
		}
	}
	return nil
}
func (r *Runtime) saveProcesses() error {
	entries := []OwnedProcess{}
	for k, p := range r.processes {
		if r.Alive(k) {
			entries = append(entries, p)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Key < entries[j].Key })
	b, e := json.Marshal(entries)
	if e != nil {
		return e
	}
	return settings.AtomicWrite(r.Path("temp", "panel-processes.json"), b, 0600)
}
func (r *Runtime) Alive(key string) bool {
	p, ok := r.processes[key]
	return ok && platform.SameProcess(p.Pid, p.Started, p.Executable)
}
func (r *Runtime) PID(key string) int {
	if r.Alive(key) {
		return r.processes[key].Pid
	}
	return 0
}
func (r *Runtime) Processes() []OwnedProcess {
	out := []OwnedProcess{}
	for k, v := range r.processes {
		if r.Alive(k) {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
func command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, exe, args...)
	platform.Configure(c)
	return c
}
func Run(ctx context.Context, exe, input string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := command(ctx, exe, args...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	b, e := cmd.CombinedOutput()
	if e != nil {
		return "", fmt.Errorf("%s: %w\n%s", filepath.Base(exe), e, strings.TrimSpace(string(b)))
	}
	return string(b), nil
}
func (r *Runtime) start(key, exe string, args ...string) error {
	return r.startWithEnv(key, exe, nil, args...)
}
func (r *Runtime) startWithEnv(key, exe string, env []string, args ...string) error {
	if r.Alive(key) {
		return nil
	}
	if !settings.Exists(exe) {
		return fmt.Errorf("component not installed: %s", exe)
	}
	if err := os.MkdirAll(r.Path("logs"), 0700); err != nil {
		return err
	}
	log, err := os.OpenFile(r.Path("logs", "go-"+strings.ReplaceAll(key, "#", "-")+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	platform.Configure(cmd)
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.Dir = filepath.Dir(exe)
	if env == nil {
		env = append(os.Environ(), "PHP_FCGI_MAX_REQUESTS=0")
	}
	cmd.Env = env
	if err = cmd.Start(); err != nil {
		log.Close()
		return err
	}
	started, path, err := platform.Identity(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		log.Close()
		return err
	}
	r.processes[key] = OwnedProcess{key, cmd.Process.Pid, started, path}
	go func() { _ = cmd.Wait(); _ = log.Close() }()
	if err = r.saveProcesses(); err != nil {
		_ = cmd.Process.Kill()
		delete(r.processes, key)
		return err
	}
	r.Log("Started " + key)
	return nil
}
func (r *Runtime) owns(key string, pid int) bool {
	if !r.Alive(key) {
		return false
	}
	target := r.processes[key].Pid
	for i := 0; i < 5 && pid > 0; i++ {
		if pid == target {
			return true
		}
		pid = platform.ParentPID(pid)
	}
	return false
}

// ServiceListening checks that the service owns the expected listener.
func (r *Runtime) ServiceListening(key string, port int) bool {
	return port > 0 && r.Alive(key) && r.owns(key, platform.ListenerPID(port))
}

func (r *Runtime) waitPort(ctx context.Context, key string, port int) error {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if !r.Alive(key) {
			return fmt.Errorf("%s exited before listening on %d; see %s", key, port, r.Path("logs"))
		}
		if pid := platform.ListenerPID(port); pid != 0 && r.owns(key, pid) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("%s: port %d not owned by this service (%s)", key, port, platform.DescribePID(platform.ListenerPID(port)))
		case <-tick.C:
		}
	}
}
func (r *Runtime) stopProcess(ctx context.Context, key string) error {
	if !r.Alive(key) {
		delete(r.processes, key)
		return nil
	}
	p := r.processes[key]
	if key == "nginx" {
		_, err := Run(ctx, p.Executable, "", "-p", slash(r.Path("soft", "nginx"))+"/", "-c", slash(r.Path("config", "panel-nginx.conf")), "-s", "quit")
		if err != nil {
			return err
		}
	} else if strings.HasPrefix(key, "mysql") {
		file, err := r.clientFile(key, r.Settings.MySQLUser, r.Settings.DatabasePassword(key))
		if err != nil {
			return err
		}
		defer os.Remove(file)
		if _, err = Run(ctx, r.Path("soft", "mysql", settings.DatabaseVersion(key), "bin", "mysqladmin.exe"), "", "--defaults-file="+file, "shutdown"); err != nil {
			return err
		}
	} else if key == "apache" {
		// Walk only this verified process tree, never taskkill by executable name.
		if err := r.killTree(p.Pid); err != nil {
			return err
		}
	} else {
		proc, err := os.FindProcess(p.Pid)
		if err != nil {
			return err
		}
		if !platform.SameProcess(p.Pid, p.Started, p.Executable) {
			return errors.New("process identity changed")
		}
		if err = proc.Kill(); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(45 * time.Second)
	for r.Alive(key) {
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not stop cleanly", key)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	delete(r.processes, key)
	return r.saveProcesses()
}
func (r *Runtime) killTree(pid int) error {
	// Apache exits when its console process tree is stopped. /T is scoped to the verified PID.
	_, err := Run(context.Background(), "taskkill.exe", "", "/PID", fmt.Sprint(pid), "/T", "/F")
	return err
}
func slash(v string) string { return strings.ReplaceAll(v, `\`, "/") }
func (r *Runtime) Operation(fn func() error) error {
	unlock, err := platform.Lock(r.Settings.Root)
	if err != nil {
		return err
	}
	defer unlock()
	s, err := settings.Load(r.Settings.Root)
	if err != nil {
		return err
	}
	*r.Settings = *s
	if err = r.Adopt(); err != nil {
		return err
	}
	return fn()
}
