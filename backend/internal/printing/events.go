package printing

import "sync"

// Event hooks for notifications and automations: a print finished or failed,
// and a finished printer has cooled down (nozzle below 50 °C).
type EventFunc func(kind, level, title, body, key string)

type printEvents struct {
	s       *Service
	mu      sync.Mutex
	last    map[int64]string
	cooling map[int64]bool
}

func (p *printEvents) observe(id int64, sn Snapshot) {
	if p.s.OnEvent == nil || sn.Status == nil {
		return
	}
	pr := p.s.Printers.Get(id)
	name := "Drucker"
	if pr != nil {
		name = pr.Name
	}
	st := sn.Status.State
	p.mu.Lock()
	before, seen := p.last[id]
	p.last[id] = st
	if seen && busyStates[before] && !busyStates[st] {
		switch st {
		case "FINISH":
			p.cooling[id] = true
			go p.s.OnEvent("print.finished", "success", "Druck fertig: "+sn.Status.Job, sn.Status.Job+" auf "+name+" ist fertig.", name)
		case "FAILED":
			go p.s.OnEvent("print.failed", "error", "Druck fehlgeschlagen: "+sn.Status.Job, sn.Status.Job+" auf "+name+" wurde abgebrochen.", name)
		}
	}
	if busyStates[st] {
		delete(p.cooling, id)
	}
	if p.cooling[id] && sn.Status.Nozzle != nil && *sn.Status.Nozzle < coolNozzle {
		delete(p.cooling, id)
		go p.s.OnEvent("print.cooled", "info", "Drucker abgekühlt: "+name, "Die Düse von "+name+" ist unter 50 °C.", name)
	}
	p.mu.Unlock()
}
