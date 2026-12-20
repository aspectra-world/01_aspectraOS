package system

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunHostLines(t *testing.T) {
	var seen []string
	out, err := RunHostLines(context.Background(), 10*time.Second, func(l string) { seen = append(seen, l) }, "sh", "-c", "echo dlstatus:1:50:x; echo fertig >&2")
	if err != nil || len(seen) != 2 || seen[0] != "dlstatus:1:50:x" || !strings.Contains(out, "fertig") {
		t.Fatalf("%v %q %q", err, seen, out)
	}
	if _, err := RunHostLines(context.Background(), 10*time.Second, nil, "sh", "-c", "echo kaputt; exit 3"); err == nil || !strings.Contains(err.Error(), "kaputt") {
		t.Fatalf("failure: %v", err)
	}
}
