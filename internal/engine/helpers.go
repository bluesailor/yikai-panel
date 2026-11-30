package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

func (r *Runtime) helper(ctx context.Context, script string, request, result any, noINI bool) error {
	if err := r.EnsureTools(); err != nil {
		return err
	}
	b, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(r.Path("temp"), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(r.Path("temp"), "go-helper-*.json")
	if err != nil {
		return err
	}
	file := f.Name()
	_ = f.Close()
	defer os.Remove(file)
	if err = settings.AtomicWrite(file, b, 0600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	args := []string{"-c", r.Path("soft", "php", r.InternalPHP(), "php.ini")}
	if noINI {
		args = []string{"-n"}
	}
	args = append(args, r.Path("soft", "db-manager", script), file)
	cmd := command(ctx, r.Path("soft", "php", r.InternalPHP(), "php.exe"), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("database helper failed: %w\n%s", err, stderr.String())
	}
	if err = json.Unmarshal(stdout.Bytes(), result); err != nil {
		return fmt.Errorf("invalid database helper response: %w", err)
	}
	return nil
}
