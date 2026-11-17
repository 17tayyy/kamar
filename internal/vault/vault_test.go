package vault

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestASecretIsSealedAndOpensOnlyForItsRepository(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v := &Vault{DB: db, KeyFile: filepath.Join(dir, "vault.key")}
	if err := v.Set("repo-a", "STRIPE_KEY", "sk_test_123456"); err != nil {
		t.Fatal(err)
	}
	if err := v.Set("repo-a", "bad name", "x"); err == nil {
		t.Error("a name that is no environment variable was taken")
	}
	var raw []byte
	db.QueryRow(`SELECT value FROM secrets WHERE name = 'STRIPE_KEY'`).Scan(&raw)
	if strings.Contains(string(raw), "sk_test") {
		t.Error("the secret is kept in the clear")
	}
	if info, _ := os.Stat(v.KeyFile); info == nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the vault's key file = %v", info)
	}
	env, err := v.Env("repo-a")
	if err != nil || env["STRIPE_KEY"] != "sk_test_123456" {
		t.Errorf("env = %v, %v", env, err)
	}
	if env, _ := v.Env("repo-b"); len(env) != 0 {
		t.Errorf("another repository gets %v", env)
	}
	list, _ := v.List("repo-a")
	if len(list) != 1 || list[0].Name != "STRIPE_KEY" {
		t.Errorf("list = %+v", list)
	}
	// The value is bound to its repository and name: moved to another row it does not open.
	db.Exec(`UPDATE secrets SET scope = 'repo-b' WHERE name = 'STRIPE_KEY'`)
	if _, err := v.Env("repo-b"); err == nil {
		t.Error("a secret opened under another repository")
	}
	if got := Redact("key is sk_test_123456!", map[string]string{"STRIPE_KEY": "sk_test_123456"}); got != "key is [secret STRIPE_KEY]!" {
		t.Errorf("redact = %q", got)
	}
}
