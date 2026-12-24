//go:build windows

package engine

import (
	"fmt"
	"net"
	"os"
	"testing"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
)

// The fixtures below never start a service: the test process and its parent
// stand in for the services, and loopback sockets for their listeners.

func recordProcess(t testing.TB, r *Runtime, key string, pid int) {
	t.Helper()
	started, path, err := platform.Identity(pid)
	if err != nil {
		t.Fatal(err)
	}
	r.processes[key] = OwnedProcess{key, pid, started, path}
}

func listen(t testing.TB, network, address string) int {
	t.Helper()
	l, err := net.Listen(network, address)
	if err != nil {
		t.Skipf("%s is unavailable: %v", network, err)
	}
	t.Cleanup(func() { l.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

// liveProjectRunning asks the live system for every project, as the desktop
// did up to 0.9.5. It is the reference for behavior and for the benchmark.
func liveProjectRunning(r *Runtime, site *settings.Site) bool {
	running := site.Enabled && r.OwnsPort(site.HTTPPort)
	if running && site.UsesPHP() && settings.OneOf(site.Database, "mysql80", "mysql57") {
		running = r.ServiceListening(site.Database, r.Settings.DatabasePort(site.Database))
	}
	if running && site.UsesPHP() {
		running = false
		pool := PoolID(site)
		for slot, port := range r.Settings.PHPPools[pool] {
			if r.ServiceListening(fmt.Sprintf("php-pool-%s#%d", pool, slot), port) {
				running = true
				break
			}
		}
	}
	return running
}

func TestStatusMatchesLiveChecks(t *testing.T) {
	up, up6 := listen(t, "tcp4", "127.0.0.1:0"), listen(t, "tcp6", "[::1]:0")
	closed, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := closed.Addr().(*net.TCPAddr).Port
	closed.Close()

	self, parent := os.Getpid(), os.Getppid()
	sites := []struct {
		name string
		site settings.Site
	}{
		{"static", settings.Site{Enabled: true, PHP: settings.PHPDisabled, Database: "none", HTTPPort: up}},
		{"static on IPv6", settings.Site{Enabled: true, PHP: settings.PHPDisabled, Database: "none", HTTPPort: up6}},
		{"disabled", settings.Site{PHP: settings.PHPDisabled, Database: "none", HTTPPort: up}},
		{"web port closed", settings.Site{Enabled: true, PHP: settings.PHPDisabled, Database: "none", HTTPPort: down}},
		{"PHP", settings.Site{Enabled: true, PHP: "8.4", Database: "sqlite", HTTPPort: up}},
		{"PHP without a pool", settings.Site{Enabled: true, PHP: "8.5", Database: "sqlite", HTTPPort: up}},
		{"MySQL 8.0", settings.Site{Enabled: true, PHP: "8.4", Database: "mysql80", HTTPPort: up}},
		{"MySQL 5.7", settings.Site{Enabled: true, PHP: "8.4", Database: "mysql57", HTTPPort: up}},
	}
	for _, test := range []struct {
		name      string
		processes map[string]int
		stale     bool
		want      []bool
	}{
		{name: "nothing started", want: make([]bool, 8)},
		{name: "all services", processes: map[string]int{"nginx": self, "mysql80": self, "php-pool-8.4#1": self},
			want: []bool{true, true, false, false, true, false, true, false}},
		{name: "web server only", processes: map[string]int{"apache": self},
			want: []bool{true, true, false, false, false, false, false, false}},
		{name: "listener held by a child process", processes: map[string]int{"nginx": parent, "mysql80": parent, "php-pool-8.4#1": parent},
			want: []bool{true, true, false, false, true, false, true, false}},
		{name: "recycled process ID", processes: map[string]int{"nginx": self, "php-pool-8.4#1": self}, stale: true, want: make([]bool, 8)},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := testRuntime(t)
			// Slot 0 is down and slot 1 is up: one process is enough.
			r.Settings.PHPPools = map[string][]int{"8.4": {down, up}}
			r.Settings.MySQL80Port, r.Settings.MySQL57Port = up, down
			for key, pid := range test.processes {
				recordProcess(t, r, key, pid)
				if test.stale {
					p := r.processes[key]
					p.Started++
					r.processes[key] = p
				}
			}
			status := r.Status()
			for i, item := range sites {
				got, live := status.ProjectRunning(&item.site), liveProjectRunning(r, &item.site)
				if got != test.want[i] || got != live {
					t.Errorf("%s: status %v, live %v, want %v", item.name, got, live, test.want[i])
				}
			}
			for _, key := range []string{"nginx", "apache", "mysql80", "php-pool-8.4#1", "unknown"} {
				for _, port := range []int{up, up6, down, 0, -1} {
					if got, live := status.ServiceListening(key, port), r.ServiceListening(key, port); got != live {
						t.Errorf("%s on %d: status %v, live %v", key, port, got, live)
					}
				}
			}
			want := 0
			if test.processes["php-pool-8.4#1"] != 0 && !test.stale {
				want = 1
			}
			if got := status.PHPProcesses(); got != want {
				t.Errorf("PHP processes: got %d, want %d", got, want)
			}
		})
	}
}

// Another program on a project's port must not make the project look up.
func TestStatusRejectsForeignListener(t *testing.T) {
	r := testRuntime(t)
	r.processes["nginx"] = OwnedProcess{Key: "nginx", Pid: 100}
	s := r.statusWith(statusProbe{
		listeners: func() map[int]int { return map[int]int{8081: 100, 8082: 103, 8083: 900, 8084: 105, 8085: 1000} },
		parents: func() map[int]int {
			return map[int]int{101: 100, 102: 101, 103: 102, 104: 103, 105: 104, 900: 4, 1000: 1001, 1001: 1000}
		},
		same: func(OwnedProcess) bool { return true },
	})
	for port, want := range map[int]bool{8081: true, 8082: true, 8083: false, 8084: false, 8085: false, 8086: false} {
		if got := s.OwnsPort(port); got != want {
			t.Errorf("port %d: got %v, want %v", port, got, want)
		}
	}
}

func TestStatusReadsSystemOnce(t *testing.T) {
	for _, test := range []struct {
		name                       string
		started                    bool
		listeners, parents, checks int
	}{
		{name: "services running", started: true, listeners: 1, parents: 1, checks: 3},
		{name: "services stopped"},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := testRuntime(t)
			ports := map[int]int{3308: 30, 9100: 40}
			for i := range 200 {
				// Workers hold the web ports, so ownership needs the tree.
				ports[10000+i] = 21
				r.Settings.Sites = append(r.Settings.Sites, &settings.Site{Enabled: true, PHP: "8.4", Database: "mysql80", HTTPPort: 10000 + i})
			}
			r.Settings.PHPPools = map[string][]int{"8.4": {9100}}
			if test.started {
				r.processes = map[string]OwnedProcess{"nginx": {Pid: 20}, "mysql80": {Pid: 30}, "php-pool-8.4#0": {Pid: 40}}
			}
			var listeners, parents, checks int
			s := r.statusWith(statusProbe{
				listeners: func() map[int]int { listeners++; return ports },
				parents:   func() map[int]int { parents++; return map[int]int{21: 20} },
				same:      func(OwnedProcess) bool { checks++; return true },
			})
			for _, site := range r.Settings.Sites {
				if got := s.ProjectRunning(site); got != test.started {
					t.Fatalf("port %d: running %v", site.HTTPPort, got)
				}
			}
			s.PHPProcesses()
			if listeners != test.listeners || parents != test.parents || checks != test.checks {
				t.Fatalf("listener tables %d, process trees %d, process checks %d; want %d, %d, %d",
					listeners, parents, checks, test.listeners, test.parents, test.checks)
			}
		})
	}
}

// BenchmarkProjectStatus measures the project part of one refresh.
func BenchmarkProjectStatus(b *testing.B) {
	for _, owner := range []struct {
		name string
		pid  int
	}{{"direct", os.Getpid()}, {"worker", os.Getppid()}} {
		for _, count := range []int{10, 100} {
			r := New(settings.Defaults(b.TempDir()))
			for range count {
				r.Settings.Sites = append(r.Settings.Sites, &settings.Site{Enabled: true, PHP: "8.4", Database: "mysql80", HTTPPort: listen(b, "tcp4", "127.0.0.1:0")})
			}
			port := listen(b, "tcp4", "127.0.0.1:0")
			r.Settings.MySQL80Port, r.Settings.PHPPools = port, map[string][]int{"8.4": {port}}
			for _, key := range []string{"nginx", "mysql80", "php-pool-8.4#0"} {
				recordProcess(b, r, key, owner.pid)
			}
			run := func(name string, refresh func() func(*settings.Site) bool) {
				b.Run(fmt.Sprintf("%s/%d/%s", owner.name, count, name), func(b *testing.B) {
					for b.Loop() {
						running := refresh()
						for _, site := range r.Settings.Sites {
							if !running(site) {
								b.Fatal("project is not running")
							}
						}
					}
				})
			}
			run("live", func() func(*settings.Site) bool {
				return func(site *settings.Site) bool { return liveProjectRunning(r, site) }
			})
			run("status", func() func(*settings.Site) bool { return r.Status().ProjectRunning })
		}
	}
}
