// Package events is aspectrad's internal event bus: updates, containers,
// disks, prints, smart home, backups and monitors publish here; notifications
// and automations listen. Delivery is asynchronous and ordered.
package events

import (
	"sync"
	"time"
)

// Kinds (stable ids: notification settings and automations refer to them).
const (
	UpdateSucceeded    = "update.succeeded"
	UpdateFailed       = "update.failed"
	ContainerDied      = "container.died"
	ContainerUnhealthy = "container.unhealthy"
	DiskFull           = "disk.full"
	PrintFinished      = "print.finished"
	PrintFailed        = "print.failed"
	PrintCooled        = "print.cooled" // finished and the nozzle is below 50 °C
	HomeState          = "home.state"   // any Home Assistant entity changed (automations)
	Motion             = "home.motion"  // a motion/occupancy sensor of an added device turned on
	HostOffline        = "host.offline"
	HostOnline         = "host.online"
	BackupSucceeded    = "backup.succeeded"
	BackupFailed       = "backup.failed"
	MonitorDown        = "monitor.down"
	MonitorUp          = "monitor.up"
)

type Event struct {
	Kind  string            `json:"kind"`
	Level string            `json:"level"` // info, success, warning, error
	Title string            `json:"title"`
	Body  string            `json:"body"`
	Key   string            `json:"key,omitempty"` // what it is about (container, printer, entity …), for cooldowns and rules
	Data  map[string]string `json:"data,omitempty"`
	At    time.Time         `json:"at"`
}

type Bus struct {
	mu   sync.Mutex
	subs []func(Event)
	ch   chan Event
	once sync.Once
}

func New() *Bus { return &Bus{ch: make(chan Event, 256)} }

func (b *Bus) Subscribe(f func(Event)) {
	b.mu.Lock()
	b.subs = append(b.subs, f)
	b.mu.Unlock()
}

// Publish never blocks the caller; a full queue drops the event.
func (b *Bus) Publish(e Event) {
	if b == nil {
		return
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	b.once.Do(func() { go b.run() })
	select {
	case b.ch <- e:
	default:
	}
}

func (b *Bus) run() {
	for e := range b.ch {
		b.mu.Lock()
		subs := append([]func(Event){}, b.subs...)
		b.mu.Unlock()
		for _, f := range subs {
			func() {
				defer func() { recover() }() // one broken listener must not stop the bus
				f(e)
			}()
		}
	}
}
