package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bluesailor/yikai-panel/internal/settings"
	resources "github.com/bluesailor/yikai-panel/src"
)

var mysqlCharset = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

func (r *Runtime) projectBackupPHP(ctx context.Context, work string, request map[string]any) (bool, error) {
	for _, entry := range []string{"go-assets/project-backup.php", "go-assets/db-config-parser.php", "Assets/DatabaseTools/database-transfer.php"} {
		body, err := resources.Files.ReadFile(entry)
		if err != nil {
			return false, err
		}
		if err = os.WriteFile(filepath.Join(work, filepath.Base(entry)), body, 0600); err != nil {
			return false, err
		}
	}
	data, err := json.Marshal(request)
	if err != nil {
		return false, err
	}
	php := r.Path("soft", "php", r.InternalPHP())
	cmd := command(ctx, filepath.Join(php, "php.exe"), "-n",
		"-d", "extension_dir="+filepath.Join(php, "ext"), "-d", "extension=sqlite3", filepath.Join(work, "project-backup.php"))
	cmd.Stdin = bytes.NewReader(data)
	var output, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &stderr
	if err = cmd.Run(); err != nil {
		return false, fmt.Errorf("project database helper: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	var result struct {
		Manual bool
	}
	err = json.Unmarshal(output.Bytes(), &result)
	return result.Manual, err
}

func (r *Runtime) snapshotProjectDatabase(ctx context.Context, snapshot *projectSnapshot, work, source string) error {
	site := &snapshot.Site
	switch site.Database {
	case "none":
		return nil
	case "sqlite":
		for _, rel := range []string{"storage", projectSQLite, projectSQLite + "-wal", projectSQLite + "-shm", "config", "config/config.php"} {
			if err := noProjectLink(filepath.Join(source, filepath.FromSlash(rel))); err != nil &&
				(!errors.Is(err, os.ErrNotExist) || rel == projectSQLite) {
				return err
			}
		}
		for _, rel := range []string{"includes", "includes/init.php", "wp-config.php"} {
			if err := noProjectLink(filepath.Join(source, filepath.FromSlash(rel))); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		_, err := r.projectBackupPHP(ctx, work, map[string]any{"action": "snapshot-sqlite", "source": source})
		snapshot.SQLite = err == nil
		return err
	case "mysql57", "mysql80":
		if !settings.ValidDatabase(site.DatabaseName) || !r.ServiceListening(site.Database, r.Settings.DatabasePort(site.Database)) {
			return errors.New("start the project's managed MySQL service before backing up")
		}
		sql := "SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME, " +
			"(SELECT COUNT(*) FROM information_schema.EVENTS WHERE EVENT_SCHEMA=s.SCHEMA_NAME), " +
			"(SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA=s.SCHEMA_NAME AND ENGINE IS NOT NULL AND ENGINE <> 'InnoDB') " +
			"FROM information_schema.SCHEMATA s WHERE s.SCHEMA_NAME=" + sqlText(site.DatabaseName) + ";"
		result, err := r.Query(ctx, site.Database, sql)
		if err != nil {
			return err
		}
		lines := strings.Split(strings.TrimSpace(result), "\n")
		if len(lines) != 2 {
			return errors.New("cannot read MySQL database metadata")
		}
		fields := strings.Fields(lines[1])
		if len(fields) != 4 || !mysqlCharset.MatchString(fields[0]) || !mysqlCharset.MatchString(fields[1]) {
			return errors.New("invalid MySQL schema metadata")
		}
		if fields[2] != "0" || fields[3] != "0" {
			return errors.New("this backup requires InnoDB tables and a database without scheduled SQL events")
		}
		snapshot.Charset, snapshot.Collation = fields[0], fields[1]
		client, err := r.clientFile(site.Database, r.Settings.MySQLUser, r.Settings.DatabasePassword(site.Database))
		if err != nil {
			return err
		}
		defer os.Remove(client)
		file, err := os.Create(filepath.Join(work, projectSQL))
		if err != nil {
			return err
		}
		defer file.Close()
		args := []string{"--defaults-file=" + client, "--single-transaction", "--skip-lock-tables", "--quick", "--hex-blob",
			"--routines", "--triggers", "--no-tablespaces", "--set-gtid-purged=OFF"}
		if site.Database == "mysql80" {
			args = append(args, "--column-statistics=0")
		}
		exe := r.Path("soft", "mysql", settings.DatabaseVersion(site.Database), "bin", "mysqldump.exe")
		cmd := command(ctx, exe, append(args, "--", site.DatabaseName)...)
		var stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = file, &stderr
		if err = cmd.Run(); err != nil {
			return fmt.Errorf("mysqldump: %w %s", err, strings.TrimSpace(stderr.String()))
		}
		return file.Close()
	default:
		return errors.New("unsupported project database")
	}
}

func (r *Runtime) restoreProjectDatabase(ctx context.Context, snapshot projectSnapshot, site *settings.Site, work string) (func() error, bool, error) {
	switch site.Database {
	case "none":
		return nil, false, nil
	case "sqlite":
		manual, err := r.projectBackupPHP(ctx, work, map[string]any{"action": "restore-sqlite", "directory": site.Directory})
		return nil, manual, err
	}
	if !settings.ValidDatabase(snapshot.Site.DatabaseName) || !mysqlCharset.MatchString(snapshot.Charset) ||
		!mysqlCharset.MatchString(snapshot.Collation) || !r.ServiceListening(site.Database, r.Settings.DatabasePort(site.Database)) {
		return nil, false, errors.New("valid metadata and the managed MySQL service are required for restore")
	}
	name := "ykrestore" + hex.EncodeToString(randBytes(10))
	password := hex.EncodeToString(randBytes(24))
	account := sqlText(name) + "@'127.0.0.1'"
	kind := site.Database
	site.DatabaseName, site.DatabaseUser, site.DatabasePassword = name, &name, &password
	manual, err := r.projectBackupPHP(ctx, work, map[string]any{
		"action": "restore-mysql", "sourceName": snapshot.Site.DatabaseName, "name": name,
		"password": password, "port": r.Settings.DatabasePort(kind), "modern": kind == "mysql80",
	})
	if err != nil {
		return nil, false, err
	}
	// CREATE without IF NOT EXISTS protects any unexpected pre-existing object.
	if _, err = r.Query(ctx, kind, "CREATE DATABASE "+name+" CHARACTER SET "+snapshot.Charset+" COLLATE "+snapshot.Collation+";"); err != nil {
		return nil, false, err
	}
	userCreated := false
	clean := func() error {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		var userErr error
		if userCreated {
			_, userErr = r.Query(cleanupCtx, kind, "DROP USER IF EXISTS "+account+";")
		}
		_, dbErr := r.Query(cleanupCtx, kind, "DROP DATABASE IF EXISTS "+name+";")
		return errors.Join(userErr, dbErr)
	}
	if _, err = r.Query(ctx, kind, "CREATE USER "+account+" IDENTIFIED BY "+sqlText(password)+";"); err != nil {
		return clean, false, err
	}
	userCreated = true
	// The importer cannot access the source schema or create executable events.
	if _, err = r.Query(ctx, kind, "GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, DROP, REFERENCES, INDEX, ALTER, CREATE TEMPORARY TABLES, LOCK TABLES, EXECUTE, CREATE VIEW, SHOW VIEW, CREATE ROUTINE, ALTER ROUTINE, TRIGGER ON "+name+".* TO "+account+";"); err != nil {
		return clean, false, err
	}
	client, err := r.clientFile(kind, name, password)
	if err != nil {
		return clean, false, err
	}
	defer os.Remove(client)
	input, err := os.Open(filepath.Join(work, "relocated.sql"))
	if err != nil {
		return clean, false, err
	}
	defer input.Close()
	exe := r.Path("soft", "mysql", settings.DatabaseVersion(kind), "bin", "mysql.exe")
	cmd := command(ctx, exe, "--defaults-file="+client, "--protocol=TCP", "--binary-mode", "--local-infile=0", "--database="+name)
	cmd.Stdin = input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Run(); err != nil {
		return clean, false, fmt.Errorf("mysql restore: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	return clean, manual, nil
}

func randBytes(size int) []byte {
	b := make([]byte, size)
	_, _ = rand.Read(b)
	return b
}
