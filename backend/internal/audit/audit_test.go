package audit

import (
	"strings"
	"testing"
)

func TestScrub(t *testing.T) {
	for _, in := range []string{
		"DB_PASSWORD=supersecret123",
		"api_key: supersecret123",
		"Authorization: Bearer supersecret123",
		"https://user:supersecret123@example.com/x",
		"x-api-key: supersecret123",
	} {
		if out := Scrub(in); strings.Contains(out, "supersecret123") {
			t.Errorf("secret leaked: %q -> %q", in, out)
		}
	}
	if Scrub("pulling image nginx:1.27") != "pulling image nginx:1.27" {
		t.Error("harmless text changed")
	}
}

func TestIsSecretKey(t *testing.T) {
	for k, want := range map[string]bool{"DB_PASSWORD": true, "JWT_SECRET": true, "API_KEY": true, "TZ": false, "PUID": false} {
		if IsSecretKey(k) != want {
			t.Errorf("%s: want %v", k, want)
		}
	}
}
