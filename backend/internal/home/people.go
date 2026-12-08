package home

import (
	"slices"
	"strings"
)

// Person is a Home Assistant person entity (presence through the companion app, router …).
type Person struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"` // home | not_home | a zone name
	Home  bool   `json:"home"`
	Since string `json:"since"` // RFC 3339 from Home Assistant
}

// Persons lists Home Assistant's person entities.
func (s *Service) Persons() []Person {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Person{}
	for id, st := range s.states {
		if !strings.HasPrefix(id, "person.") {
			continue
		}
		name, _ := st.Attributes["friendly_name"].(string)
		if name == "" {
			name = strings.TrimPrefix(id, "person.")
		}
		out = append(out, Person{ID: id, Name: name, State: st.State, Home: st.State == "home", Since: st.LastChanged})
	}
	slices.SortFunc(out, func(a, b Person) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// HomeCount: how many people are at home.
func (s *Service) HomeCount() int {
	n := 0
	for _, p := range s.Persons() {
		if p.Home {
			n++
		}
	}
	return n
}

// EntityInfo is a short view of any entity, for pickers in the settings.
type EntityInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Domain string `json:"domain"`
	Class  string `json:"class,omitempty"`
	State  string `json:"state"`
}

// EntitiesOf lists all entities of the given domains (not only added devices).
func (s *Service) EntitiesOf(domains ...string) []EntityInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []EntityInfo{}
	for id, st := range s.states {
		d := domainOf(id)
		if !slices.Contains(domains, d) {
			continue
		}
		name, _ := st.Attributes["friendly_name"].(string)
		class, _ := st.Attributes["device_class"].(string)
		out = append(out, EntityInfo{ID: id, Name: name, Domain: d, Class: class, State: st.State})
	}
	slices.SortFunc(out, func(a, b EntityInfo) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	return out
}
