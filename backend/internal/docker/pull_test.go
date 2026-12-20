package docker

import "testing"

func TestPullLayersFraction(t *testing.T) {
	var p pullLayers
	var got []float64
	see := func(id, st string, cur, total int64) {
		if f, ok := p.see(id, st, cur, total); ok {
			got = append(got, f)
		}
	}
	see("1.25-alpine", "Pulling from library/nginx", 0, 0) // tag line: ignored
	see("aaaaaaaaaaaa", "Already exists", 0, 0)
	see("bbbbbbbbbbbb", "Pulling fs layer", 0, 0)
	see("bbbbbbbbbbbb", "Downloading", 50, 100)
	see("bbbbbbbbbbbb", "Downloading", 100, 100)
	see("bbbbbbbbbbbb", "Extracting", 50, 100)
	see("bbbbbbbbbbbb", "Pull complete", 0, 0)
	see("", "Digest: sha256:abc", 0, 0)
	if len(got) < 3 || got[len(got)-1] != 1 {
		t.Fatalf("fractions %v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i] < got[i-1] {
			t.Fatalf("went back: %v", got)
		}
	}
	// half of layer b downloaded, layer a there: (1 + 0.35) / 2
	if got[0] < 0.67 || got[0] > 0.68 {
		t.Fatalf("mid download %v", got)
	}
}
