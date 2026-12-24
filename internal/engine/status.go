package engine

import (
	"fmt"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
)

// Status shares the listener table, process tree and service identity checks
// across the projects in one refresh. Each lookup runs only when needed.
//
// A Status describes one moment: take a new one for every refresh and do not
// keep it. Code that starts, stops or waits for a service must use the live
// checks of Runtime. Like Runtime, it is not safe for concurrent use.
type Status struct {
	r                  *Runtime
	probe              statusProbe
	listeners, parents map[int]int
	running            map[string]bool
}

type statusProbe struct {
	listeners, parents func() map[int]int
	same               func(OwnedProcess) bool
}

func (r *Runtime) Status() *Status {
	return r.statusWith(statusProbe{
		listeners: platform.Listeners,
		parents:   platform.Parents,
		same: func(p OwnedProcess) bool {
			return platform.SameProcess(p.Pid, p.Started, p.Executable)
		},
	})
}

func (r *Runtime) statusWith(probe statusProbe) *Status {
	return &Status{r: r, probe: probe, running: map[string]bool{}}
}

// Alive reports whether the recorded process of a service is still running.
func (s *Status) Alive(key string) bool {
	running, known := s.running[key]
	if !known {
		p, ok := s.r.processes[key]
		running = ok && s.probe.same(p)
		s.running[key] = running
	}
	return running
}

// ServiceListening is Runtime.ServiceListening at the moment of this Status.
func (s *Status) ServiceListening(key string, port int) bool {
	// Alive comes first: with services stopped, no system table is read.
	if port <= 0 || !s.Alive(key) {
		return false
	}
	if s.listeners == nil {
		s.listeners = s.probe.listeners()
	}
	return descends(s.listeners[port], s.r.processes[key].Pid, func(pid int) int {
		if s.parents == nil {
			s.parents = s.probe.parents()
		}
		return s.parents[pid]
	})
}

// OwnsPort is Runtime.OwnsPort at the moment of this Status.
func (s *Status) OwnsPort(port int) bool {
	return s.ServiceListening("nginx", port) || s.ServiceListening("apache", port)
}

// TransferListening reports whether every file transfer listener is up.
func (s *Status) TransferListening(o TransferOptions) bool {
	for _, port := range o.listenerPorts() {
		if !s.ServiceListening(TransferService, port) {
			return false
		}
	}
	port, err := s.r.savedTransferFilesystemPort()
	return err == nil && (port == 0 || s.ServiceListening(transferFilesystemService, port))
}

// ProjectRunning reports whether everything a project needs is listening:
// the web server and, for a PHP project, its MySQL server and at least one
// process of its PHP pool.
func (s *Status) ProjectRunning(site *settings.Site) bool {
	if !site.Enabled || !s.OwnsPort(site.HTTPPort) {
		return false
	}
	if !site.UsesPHP() {
		return true
	}
	if settings.OneOf(site.Database, "mysql80", "mysql57") && !s.ServiceListening(site.Database, s.r.Settings.DatabasePort(site.Database)) {
		return false
	}
	pool := PoolID(site)
	for slot, port := range s.r.Settings.PHPPools[pool] {
		if s.ServiceListening(fmt.Sprintf("php-pool-%s#%d", pool, slot), port) {
			return true
		}
	}
	return false
}

// PHPProcesses counts the PHP pool processes that are listening.
func (s *Status) PHPProcesses() int {
	count := 0
	for pool, ports := range s.r.Settings.PHPPools {
		for slot, port := range ports {
			if s.ServiceListening(fmt.Sprintf("php-pool-%s#%d", pool, slot), port) {
				count++
			}
		}
	}
	return count
}

// descends reports whether pid is target or one of its close descendants. A
// web server's listener can belong to a worker instead of the main process.
func descends(pid, target int, parent func(int) int) bool {
	for i := 0; i < 5 && pid > 0; i++ {
		if pid == target {
			return true
		}
		pid = parent(pid)
	}
	return false
}
