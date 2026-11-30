package engine

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/bluesailor/yikai-panel/internal/platform"
	"github.com/bluesailor/yikai-panel/internal/settings"
)

func (r *Runtime) HeidiSQLAvailable() bool {
	return settings.Exists(r.Path("soft", "heidisql", "heidisql.exe"))
}
func heidiEncrypt(text string) (string, bool) {
	if text == "" {
		return "", true
	}
	saltBytes := make([]byte, 1)
	if _, err := rand.Read(saltBytes); err != nil {
		return "", false
	}
	salt := int(saltBytes[0]%9) + 1
	var b strings.Builder
	for _, c := range text {
		if c > 255 {
			return "", false
		}
		v := int(c) + salt
		if v > 255 {
			v -= 255
		}
		fmt.Fprintf(&b, "%02X", v)
	}
	fmt.Fprint(&b, salt)
	return b.String(), true
}
func (r *Runtime) OpenHeidiSQL(ctx context.Context, s *settings.Site) error {
	if !r.HeidiSQLAvailable() {
		return fmt.Errorf("HeidiSQL is not installed")
	}
	if settings.OneOf(s.Database, "mysql57", "mysql80") {
		if err := r.startDatabase(ctx, s.Database); err != nil {
			return err
		}
	} else if s.Database != "sqlite" {
		return fmt.Errorf("project has no database")
	}
	path := r.Path("soft", "heidisql", "portable_settings.txt")
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	prefix := `Servers\Yikai\` + s.ID + `\`
	lines := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(old), "\r\n", "\n"), "\n") {
		if line == "" || strings.HasPrefix(strings.ToLower(line), strings.ToLower(prefix)) || strings.HasPrefix(line, `Servers\Yikai\Folder<`) || strings.HasPrefix(line, "Updatecheck<") || strings.HasPrefix(line, "DoUsageStatistics<") {
			continue
		}
		lines = append(lines, line)
	}
	add := func(key string, kind int, value string) {
		lines = append(lines, fmt.Sprintf("%s<|||>%d<|||>%s", key, kind, value))
	}
	add("Updatecheck", 3, "0")
	add("DoUsageStatistics", 3, "0")
	add(`Servers\Yikai\Folder`, 3, "1")
	if s.Database == "sqlite" {
		add(prefix+"NetType", 3, "10")
		add(prefix+"Host", 1, r.sqlitePath(s))
		add(prefix+"Library", 1, "sqlite3.dll")
		add(prefix+"User", 1, "")
		add(prefix+"Password", 1, "")
	} else {
		user, password := r.Settings.MySQLUser, r.Settings.DatabasePassword(s.Database)
		if s.DatabaseUser != nil && s.DatabasePassword != nil {
			user, password = *s.DatabaseUser, *s.DatabasePassword
		}
		encrypted, ok := heidiEncrypt(password)
		add(prefix+"NetType", 3, "0")
		add(prefix+"Host", 1, "127.0.0.1")
		add(prefix+"Port", 1, fmt.Sprint(r.Settings.DatabasePort(s.Database)))
		add(prefix+"User", 1, user)
		add(prefix+"Password", 1, encrypted)
		prompt := "0"
		if !ok {
			prompt = "1"
		}
		add(prefix+"LoginPrompt", 3, prompt)
		library := "libmysql-8.4.0.dll"
		if s.Database == "mysql57" {
			library = "libmariadb.dll"
		}
		add(prefix+"Library", 1, library)
		add(prefix+"Databases", 1, s.DatabaseName)
	}
	if err = settings.Backup(path, r.Settings.Root); err != nil {
		return err
	}
	if err = settings.AtomicWrite(path, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0600); err != nil {
		return err
	}
	cmd := exec.Command(r.Path("soft", "heidisql", "heidisql.exe"), `--description=Yikai\`+s.ID)
	platform.Configure(cmd)
	cmd.Dir = r.Path("soft", "heidisql")
	if err = cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
func (r *Runtime) sqlitePath(s *settings.Site) string {
	return s.Directory + string(os.PathSeparator) + "storage" + string(os.PathSeparator) + "database.sqlite"
}
