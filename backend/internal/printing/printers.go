package printing

import (
	"database/sql"
	"log/slog"
	"net/netip"
	"sync"
	"time"
)

// Printer as stored (the access code never leaves the server).
type Printer struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Host   string `json:"host"` // empty: a cloud printer without an address in the home network
	Serial string `json:"serial"`
	Source string `json:"source"` // lan | cloud
}

type printerRow struct {
	Printer
	accessCode string
}

// Printers holds all printers and their live connections.
type Printers struct {
	db      *sql.DB
	log     *slog.Logger
	connect Connector
	// test hook: ports for MQTT/FTP/camera (0 = Bambu's)
	ports [3]int

	mu        sync.Mutex
	conns     map[int64]Conn
	listeners []func(id int64, s Snapshot)
	cloud     func() *CloudAccount
}

func newPrinters(db *sql.DB, log *slog.Logger, connect Connector, cloud func() *CloudAccount) *Printers {
	return &Printers{db: db, log: log, connect: connect, conns: map[int64]Conn{}, cloud: cloud}
}

func (p *Printers) rows(where string, args ...any) []printerRow {
	rs, err := p.db.Query("SELECT id, name, host, serial, source, access_code FROM printers "+where+" ORDER BY id", args...)
	if err != nil {
		return nil
	}
	defer rs.Close()
	out := []printerRow{}
	for rs.Next() {
		var r printerRow
		if rs.Scan(&r.ID, &r.Name, &r.Host, &r.Serial, &r.Source, &r.accessCode) == nil {
			out = append(out, r)
		}
	}
	return out
}

func (p *Printers) List() []Printer {
	out := []Printer{}
	for _, r := range p.rows("") {
		out = append(out, r.Printer)
	}
	return out
}

func (p *Printers) Get(id int64) *Printer {
	r := p.rows("WHERE id = ?", id)
	if len(r) == 0 {
		return nil
	}
	return &r[0].Printer
}

// First is the printer pages and the queue use when nothing else is said.
func (p *Printers) First() *Printer {
	l := p.List()
	if len(l) == 0 {
		return nil
	}
	return &l[0]
}

func (p *Printers) access(r printerRow) Access {
	return Access{Host: r.Host, Serial: r.Serial, AccessCode: r.accessCode, MQTTPort: p.ports[0], FTPPort: p.ports[1], CameraPort: p.ports[2]}
}

// Access for FTPS and the camera in the home network; nil without an address.
func (p *Printers) Access(id int64) *Access {
	r := p.rows("WHERE id = ?", id)
	if len(r) == 0 || r[0].Host == "" {
		return nil
	}
	a := p.access(r[0])
	return &a
}

func (p *Printers) Snapshot(id int64) *Snapshot {
	p.mu.Lock()
	c := p.conns[id]
	p.mu.Unlock()
	if c == nil {
		return nil
	}
	s := c.Snapshot()
	return &s
}

func (p *Printers) Conn(id int64) Conn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.conns[id]
}

// OnReport registers a listener for every report of every printer.
func (p *Printers) OnReport(fn func(id int64, s Snapshot)) {
	p.mu.Lock()
	p.listeners = append(p.listeners, fn)
	p.mu.Unlock()
}

func (p *Printers) open(r printerRow) {
	p.mu.Lock()
	if old := p.conns[r.ID]; old != nil {
		old.Close()
	}
	p.mu.Unlock()
	a := p.access(r)
	if r.Source == "cloud" {
		acc := p.cloud()
		if acc == nil || acc.Token == "" {
			p.mu.Lock()
			p.conns[r.ID] = signedOut{}
			p.mu.Unlock()
			return
		}
		a.Cloud = &CloudLogin{UID: acc.UID, Token: acc.Token}
	}
	id := r.ID
	c := p.connect(a, p.log, func(s Snapshot) {
		p.mu.Lock()
		ls := append([]func(int64, Snapshot){}, p.listeners...)
		p.mu.Unlock()
		for _, l := range ls {
			l(id, s)
		}
	})
	p.mu.Lock()
	p.conns[r.ID] = c
	p.mu.Unlock()
}

type PrinterInput struct {
	Name       string `json:"name"`
	Host       string `json:"host"`
	Serial     string `json:"serial"`
	AccessCode string `json:"accessCode"` // empty on change: keep the stored code
	Source     string `json:"source"`
}

func (p *Printers) Save(in PrinterInput, id int64) (int64, error) {
	if in.Source == "" {
		in.Source = "lan"
	}
	if id == 0 {
		res, err := p.db.Exec("INSERT INTO printers (name, host, serial, source, access_code, created_at) VALUES (?, ?, ?, ?, ?, ?)",
			in.Name, in.Host, in.Serial, in.Source, in.AccessCode, time.Now().UnixMilli())
		if err != nil {
			return 0, err
		}
		id, _ = res.LastInsertId()
	} else {
		var code any
		if in.AccessCode != "" {
			code = in.AccessCode
		}
		if _, err := p.db.Exec("UPDATE printers SET name = ?, host = ?, serial = ?, source = ?, access_code = COALESCE(?, access_code) WHERE id = ?",
			in.Name, in.Host, in.Serial, in.Source, code, id); err != nil {
			return 0, err
		}
	}
	if r := p.rows("WHERE id = ?", id); len(r) > 0 {
		p.open(r[0])
	}
	return id, nil
}

func (p *Printers) Remove(id int64) bool {
	p.mu.Lock()
	if c := p.conns[id]; c != nil {
		c.Close()
		delete(p.conns, id)
	}
	p.mu.Unlock()
	res, err := p.db.Exec("DELETE FROM printers WHERE id = ?", id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

func (p *Printers) Start() {
	for _, r := range p.rows("") {
		p.open(r)
	}
}

// Found: a printer announced itself in the home network. A printer without an
// address gets it; one whose address was an IP that changed (DHCP) follows it.
// A printer given by host name keeps it.
func (p *Printers) Found(f Found) {
	for _, r := range p.rows("WHERE serial = ?", f.Serial) {
		if r.Host == f.Host {
			continue
		}
		if _, err := netip.ParseAddr(r.Host); r.Host != "" && err != nil {
			continue
		}
		if _, err := p.db.Exec("UPDATE printers SET host = ? WHERE id = ?", f.Host, r.ID); err != nil {
			continue
		}
		p.log.Info("printer found in the home network", "printer", r.ID, "host", f.Host)
		if r.Source == "lan" {
			r.Host = f.Host
			p.open(r)
		}
	}
}

// ReconnectCloud after signing in to or out of the Bambu account.
func (p *Printers) ReconnectCloud() {
	for _, r := range p.rows("WHERE source = 'cloud'") {
		p.open(r)
	}
}

func (p *Printers) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		c.Close()
	}
	p.conns = map[int64]Conn{}
}
