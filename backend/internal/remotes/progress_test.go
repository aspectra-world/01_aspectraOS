package remotes

import (
	"strings"
	"testing"

	"aspectra.local/aspectrad/internal/agent"
)

func TestDecodeUpdate(t *testing.T) {
	var steps []string
	report := func(s string, p int) { steps = append(steps, s) }
	res, err := decodeUpdate(strings.NewReader(`{"progress":{"step":"Image laden","pct":5}}
{"progress":{"step":"Image laden","pct":40}}
{"result":{"updated":true,"image":"nginx:1"}}
`), report)
	if err != nil || !res.Updated || res.Image != "nginx:1" || len(steps) != 2 {
		t.Fatalf("stream: %+v %v %v", res, err, steps)
	}
	// an agent before 0.12.5 answers with the result alone
	res, err = decodeUpdate(strings.NewReader(`{"updated":true,"image":"nginx:2","rolledBack":false}`), report)
	if err != nil || !res.Updated || res.Image != "nginx:2" {
		t.Fatalf("old agent: %+v %v", res, err)
	}
	if _, err := decodeUpdate(strings.NewReader(`{"progress":{"step":"x","pct":1}}`), report); err == nil {
		t.Fatal("cut-off answer accepted")
	}
	var _ agent.Progress = report
}
