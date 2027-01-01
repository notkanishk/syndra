package repoguard

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// A secret in a compose file has no default. A literal fallback meant every
// deployment that forgot to set the value shipped the same published
// credential; `${VAR:?message}` makes a missing value a startup error instead.
// Both compose files are read, so an override cannot bring a default back.
var composeSecretDefault = regexp.MustCompile(`\$\{(POSTGRES_PASSWORD|SYNDRA_API_KEY|SESSION_SECRET)(:?-)[^}]+\}`)

func TestComposeSecretsHaveNoDefault(t *testing.T) {
	root := repoRoot(t)
	for _, name := range []string{"docker-compose.yml", "docker-compose.staging.yml"} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range composeSecretDefault.FindAll(b, -1) {
			t.Errorf("%s: %s gives a secret a default; use ${VAR:?message}", name, m)
		}
	}
}
