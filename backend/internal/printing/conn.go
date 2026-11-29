package printing

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// Access is what a connection needs. LAN mode: the printer's address, user
// "bblp", the access code. Cloud: Bambu's broker with "u_<uid>" and the token.
type Access struct {
	Host       string
	Serial     string
	AccessCode string
	Cloud      *CloudLogin
	// MQTTPort/FTPPort/CameraPort default to 8883/990/6000 (tests use others).
	MQTTPort, FTPPort, CameraPort, RTSPPort int
}

type CloudLogin struct{ UID, Token string }

func (a Access) mqttPort() int   { return or(a.MQTTPort, 8883) }
func (a Access) ftpPort() int    { return or(a.FTPPort, 990) }
func (a Access) cameraPort() int { return or(a.CameraPort, 6000) }

func or(v, d int) int {
	if v == 0 {
		return d
	}
	return v
}

// Snapshot is the live state of one printer.
type Snapshot struct {
	Connection string  `json:"connection"` // connecting | online | error
	Error      string  `json:"error"`
	LastReport int64   `json:"lastReport"` // ms, 0 before the first one
	Status     *Status `json:"status"`
	Trays      []Tray  `json:"trays"`
	Firmware   string  `json:"firmware"`
}

// Conn is one printer connection (an interface so tests can hand in fakes).
type Conn interface {
	Snapshot() Snapshot
	Send(command any) error
	Close()
}

// Connector opens a connection; onReport is called with every report.
type Connector func(a Access, log *slog.Logger, onReport func(Snapshot)) Conn

// cloudBroker is Bambu's MQTT broker for printers bound to an account.
var (
	cloudBroker = "tls://us.mqtt.bambulab.com:8883"
	cloudTLS    = &tls.Config{MinVersion: tls.VersionTLS12} // tests: the simulator's own certificate
)

const pushallEvery = 5 * time.Minute

type mqttConn struct {
	mu      sync.Mutex
	client  mqtt.Client
	request string
	print   obj
	snap    Snapshot
	stop    chan struct{}
}

// ConnectMQTT is the real connection: MQTT over TLS on port 8883.
func ConnectMQTT(a Access, log *slog.Logger, onReport func(Snapshot)) Conn {
	c := &mqttConn{request: "device/" + a.Serial + "/request", print: obj{}, snap: Snapshot{Connection: "connecting", Trays: []Tray{}}, stop: make(chan struct{})}
	opts := mqtt.NewClientOptions()
	where := a.Host
	if a.Cloud != nil {
		opts.AddBroker(cloudBroker)
		opts.SetUsername("u_" + a.Cloud.UID)
		opts.SetPassword(a.Cloud.Token)
		opts.SetTLSConfig(cloudTLS)
		where = "Bambu-Konto"
	} else {
		opts.AddBroker(fmt.Sprintf("tls://%s:%d", a.Host, a.mqttPort()))
		opts.SetUsername("bblp")
		opts.SetPassword(a.AccessCode)
		// The printer's certificate is self-signed; the connection stays in the home network.
		opts.SetTLSConfig(&tls.Config{InsecureSkipVerify: true}) //nolint:gosec
	}
	opts.SetClientID(fmt.Sprintf("aspectra-%s-%d", a.Serial, time.Now().UnixNano()%1e6))
	opts.SetConnectTimeout(10 * time.Second)
	opts.SetAutoReconnect(true)
	opts.SetMaxReconnectInterval(60 * time.Second)
	opts.SetCleanSession(true)
	opts.SetOrderMatters(false)
	opts.SetOnConnectHandler(func(cl mqtt.Client) {
		c.mu.Lock()
		c.snap.Connection, c.snap.Error = "online", ""
		c.mu.Unlock()
		cl.Subscribe("device/"+a.Serial+"/report", 0, func(_ mqtt.Client, m mqtt.Message) { c.onMessage(m.Payload(), onReport) })
		cl.Publish(c.request, 0, false, mustJSON(pushall))
		cl.Publish(c.request, 0, false, mustJSON(getVersion))
		log.Info("printer connected", "host", where)
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		c.mu.Lock()
		c.snap.Connection, c.snap.Error = "connecting", err.Error()
		c.mu.Unlock()
		log.Warn("printer connection lost", "host", where, "err", err)
	})
	c.client = mqtt.NewClient(opts)
	// First connect with our own retry, so a wrong access code shows as an error
	// at once (paho's ConnectRetry keeps trying silently); later drops are
	// handled by paho's auto-reconnect.
	go func() {
		for {
			tok := c.client.Connect()
			tok.Wait()
			err := tok.Error()
			if err == nil {
				return
			}
			c.mu.Lock()
			c.snap.Connection, c.snap.Error = "error", err.Error()
			c.mu.Unlock()
			log.Warn("printer connection problem", "host", where, "err", err)
			select {
			case <-c.stop:
				return
			case <-time.After(15 * time.Second):
			}
		}
	}()
	// partial updates can be missed while offline: ask for the full state now and then
	go func() {
		t := time.NewTicker(pushallEvery)
		defer t.Stop()
		for {
			select {
			case <-c.stop:
				return
			case <-t.C:
				if c.client.IsConnectionOpen() {
					c.client.Publish(c.request, 0, false, mustJSON(pushall))
				}
			}
		}
	}()
	return c
}

func (c *mqttConn) onMessage(payload []byte, onReport func(Snapshot)) {
	var msg obj
	if json.Unmarshal(payload, &msg) != nil {
		return
	}
	if info, ok := msg["info"]; ok {
		if fw := parseFirmware(info); fw != "" {
			c.mu.Lock()
			c.snap.Firmware = fw
			c.mu.Unlock()
		}
		return
	}
	update, ok := isObj(msg["print"])
	if !ok {
		return
	}
	c.mu.Lock()
	c.print = mergeReport(c.print, update)
	st := parseStatus(c.print)
	c.snap.Status = &st
	c.snap.Trays = parseTrays(c.print)
	c.snap.LastReport = time.Now().UnixMilli()
	c.snap.Connection, c.snap.Error = "online", ""
	snap := c.snap
	c.mu.Unlock()
	onReport(snap)
}

func (c *mqttConn) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

// Send publishes a command; while the connection is down it is dropped, not
// queued: a start or a pause hours later would be a surprise at the printer.
func (c *mqttConn) Send(command any) error {
	if !c.client.IsConnectionOpen() {
		return fmt.Errorf("Drucker nicht verbunden")
	}
	t := c.client.Publish(c.request, 0, false, mustJSON(command))
	t.WaitTimeout(5 * time.Second)
	return t.Error()
}

func (c *mqttConn) Close() {
	select {
	case <-c.stop:
	default:
		close(c.stop)
	}
	c.client.Disconnect(250)
}

// signedOut stands for a cloud printer while no one is signed in.
type signedOut struct{}

func (signedOut) Snapshot() Snapshot {
	return Snapshot{Connection: "error", Error: "no-account", Trays: []Tray{}}
}
func (signedOut) Send(any) error { return fmt.Errorf("no-account") }
func (signedOut) Close()         {}
