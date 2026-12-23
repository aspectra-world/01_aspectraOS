package apps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{{"1.2.10", "1.2.9", 1}, {"v3.4.2", "3.4.2", 0}, {"2026.11.3", "2026.11.10", -1}, {"32.0.3", "32.0.3", 0}, {"2.0", "2.0.1", -1}}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("%s vs %s = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestEnvRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	in := map[string]string{"A": "plain", "B": "it's 'quoted' $x `y`", "C": ""}
	if err := writeEnv(p, in); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("env file mode %v", st.Mode().Perm())
	}
	out := readEnv(p)
	for k, v := range in {
		if out[k] != v {
			t.Errorf("%s: %q != %q", k, out[k], v)
		}
	}
}

func TestBuildEnvKeepsSecrets(t *testing.T) {
	m := &Manager{DataDir: t.TempDir()}
	man := &Manifest{ID: "x", Port: 1, Secrets: []GeneratedSecret{{Key: "DB_PASSWORD", Length: 24}},
		Env: []EnvField{{Key: "NAME", Label: "Name", Required: true, Pattern: "^[a-z]+$"}}}
	env, err := m.buildEnv(man, nil, map[string]string{"NAME": "abc"})
	if err != nil || len(env["DB_PASSWORD"]) != 24 {
		t.Fatalf("first build: %v %q", err, env["DB_PASSWORD"])
	}
	env2, _ := m.buildEnv(man, env, nil)
	if env2["DB_PASSWORD"] != env["DB_PASSWORD"] || env2["NAME"] != "abc" {
		t.Error("existing values not preserved")
	}
	if _, err := m.buildEnv(man, nil, map[string]string{"NAME": "ABC"}); err == nil {
		t.Error("pattern not enforced")
	}
	if _, err := m.buildEnv(man, nil, map[string]string{"NAME": "a\nINJECT=1"}); err == nil {
		t.Error("newline injection not rejected")
	}
}

func TestCatalogLoads(t *testing.T) {
	dir := os.Getenv("ASPECTRA_CATALOG")
	if dir == "" {
		dir = "../../../catalog"
	}
	c, err := LoadCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Errors) > 0 {
		t.Fatalf("invalid manifests: %v", c.Errors)
	}
	for _, id := range []string{"immich", "jellyfin", "nextcloud", "home-assistant", "pihole", "adguard-home", "syncthing", "paperless", "vaultwarden", "audiobookshelf", "mealie"} {
		if _, ok := c.Apps[id]; !ok {
			t.Errorf("missing app %s", id)
		}
	}
}
