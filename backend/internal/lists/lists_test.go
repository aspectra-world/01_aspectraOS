package lists

import (
	"path/filepath"
	"testing"

	"aspectra.local/aspectrad/internal/store"
)

func TestLists(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "db"))
	defer st.DB.Close()
	s := New(st)
	var changes int
	s.OnChange = func(List, bool) { changes++ }
	all := s.All()
	if len(all) != 2 || all[0].Kind != "shopping" {
		t.Fatalf("defaults %+v", all)
	}
	l, err := s.AddItem("einkauf", " Milch ", "robin")
	if err != nil || len(l.Items) != 1 || l.Items[0].Text != "Milch" {
		t.Fatalf("%v %+v", err, l)
	}
	done := true
	s.SetItem("einkauf", l.Items[0].ID, nil, &done)
	l, _ = s.AddItem("einkauf", "milch", "anna") // again: undone instead of a duplicate
	if len(l.Items) != 1 || l.Items[0].Done {
		t.Errorf("duplicate %+v", l.Items)
	}
	s.AddItem("einkauf", "Brot", "")
	s.SetItem("einkauf", l.Items[0].ID, nil, &done)
	l, _ = s.ClearDone("einkauf")
	if len(l.Items) != 1 || l.Items[0].Text != "Brot" {
		t.Errorf("clear %+v", l.Items)
	}
	note := "WLAN: Gast"
	if l, err := s.Update("notizen", nil, &note); err != nil || l.Note != note {
		t.Error("note")
	}
	n, _ := s.Create("Baumarkt", "shopping")
	if err := s.Delete(n.ID); err != nil || len(s.All()) != 2 {
		t.Error("delete")
	}
	if _, err := s.AddItem("einkauf", "", ""); err == nil {
		t.Error("empty item")
	}
	if _, err := s.AddItem("gibtsnicht", "x", ""); err != ErrNotFound {
		t.Error("unknown list")
	}
	if _, err := s.Create("x", "todo"); err == nil {
		t.Error("kind")
	}
	if changes != 9 {
		t.Errorf("changes %d", changes)
	}
}
