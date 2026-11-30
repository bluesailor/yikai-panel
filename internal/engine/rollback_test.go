package engine

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/bluesailor/yikai-panel/internal/settings"
	resources "github.com/bluesailor/yikai-panel/src"
)

func TestGoDatabaseHelperPreservesLegacyRollback(t *testing.T) {
	r := testRuntime(t)
	original, err := resources.Files.ReadFile("Assets/DatabaseTools/root-config-sync.php")
	if err != nil {
		t.Fatal(err)
	}
	preview := []byte(strings.ReplaceAll(string(original), "'/phpstudy-transfer.php'", "'/db-config-parser.php'"))
	legacyPath := r.Path("soft", "db-manager", "root-config-sync.php")
	if err = settings.AtomicWrite(legacyPath, preview, 0600); err != nil {
		t.Fatal(err)
	}
	if err = r.EnsureTools(); err != nil {
		t.Fatal(err)
	}
	legacy, _ := os.ReadFile(legacyPath)
	goHelper, _ := os.ReadFile(r.Path("soft", "db-manager", "go-root-config-sync.php"))
	if !bytes.Equal(legacy, original) || !bytes.Equal(goHelper, preview) {
		t.Fatal("legacy and Go helpers were not separated")
	}
	if err = os.WriteFile(legacyPath, []byte("user customization"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = r.EnsureTools(); err != nil {
		t.Fatal(err)
	}
	legacy, _ = os.ReadFile(legacyPath)
	if string(legacy) != "user customization" {
		t.Fatal("legacy customization overwritten")
	}
}
