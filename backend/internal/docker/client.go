// Package docker is a minimal Docker Engine API client over the local unix
// socket. It exposes only the operations aspectraOS needs; nothing here is
// reachable from the network except through validated API handlers.
package docker

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	hc    *http.Client
	base  string // "http://docker" (local socket) or the agent's https URL
	token string // bearer token for a remote agent
}

func New(socket string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
		MaxIdleConns: 8,
	}
	return &Client{hc: &http.Client{Transport: tr}, base: "http://docker"}
}

// NewRemote talks to an aspectra-agent on another Docker host. The agent's
// self-signed certificate is pinned by its SHA-256 fingerprint, so no CA is
// involved and a different certificate is always rejected.
// NewHTTP talks plain HTTP to baseURL (tests; agents are always reached with NewRemote).
func NewHTTP(baseURL, token string) *Client {
	return &Client{hc: &http.Client{}, base: strings.TrimRight(baseURL, "/"), token: token}
}

func NewRemote(baseURL, token, fingerprint string) *Client {
	want := strings.ToLower(strings.ReplaceAll(fingerprint, ":", ""))
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS13,
			InsecureSkipVerify: true, // replaced by the pin check below
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				if len(raw) == 0 {
					return errors.New("Agent sendet kein Zertifikat")
				}
				sum := sha256.Sum256(raw[0])
				if hex.EncodeToString(sum[:]) != want {
					return errors.New("Zertifikat des Agents passt nicht zum Verbindungsschlüssel")
				}
				return nil
			},
		},
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConns:        4,
		IdleConnTimeout:     30 * time.Second,
	}
	return &Client{hc: &http.Client{Transport: tr}, base: strings.TrimRight(baseURL, "/"), token: token}
}

// CertFingerprint is the pin format used by NewRemote.
func CertFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return e.Message }

func IsNotFound(err error) bool {
	var a *APIError
	return errors.As(err, &a) && a.Status == 404
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = strings.NewReader(string(b))
	}
	u := c.base + "/v1.44" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Docker nicht erreichbar: %w", err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		var m struct{ Message string }
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		json.Unmarshal(b, &m)
		if m.Message == "" {
			m.Message = strings.TrimSpace(string(b))
		}
		return nil, &APIError{Status: resp.StatusCode, Message: m.Message}
	}
	return resp, nil
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	resp, err := c.do(ctx, http.MethodGet, path, q, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) simple(ctx context.Context, method, path string, q url.Values, body any) error {
	resp, err := c.do(ctx, method, path, q, body)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}

// ---- validation ----

var (
	idRe    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	imageRe = regexp.MustCompile(`^[a-z0-9]+([._/:@-][a-zA-Z0-9]+)*$`)
)

func ValidID(s string) bool    { return idRe.MatchString(s) }
func ValidImage(s string) bool { return len(s) < 256 && imageRe.MatchString(s) }

// ---- system ----

type Version struct {
	Version       string `json:"Version"`
	APIVersion    string `json:"ApiVersion"`
	Os            string `json:"Os"`
	Arch          string `json:"Arch"`
	KernelVersion string `json:"KernelVersion"`
}

func (c *Client) Version(ctx context.Context) (Version, error) {
	var v Version
	return v, c.getJSON(ctx, "/version", nil, &v)
}

func (c *Client) Ping(ctx context.Context) error {
	return c.simple(ctx, http.MethodGet, "/_ping", nil, nil)
}

// ---- containers ----

type Port struct {
	IP          string `json:"IP"`
	PrivatePort int    `json:"PrivatePort"`
	PublicPort  int    `json:"PublicPort"`
	Type        string `json:"Type"`
}

type ContainerSummary struct {
	ID      string            `json:"Id"`
	Names   []string          `json:"Names"`
	Image   string            `json:"Image"`
	ImageID string            `json:"ImageID"`
	Created int64             `json:"Created"`
	State   string            `json:"State"`
	Status  string            `json:"Status"`
	Ports   []Port            `json:"Ports"`
	Labels  map[string]string `json:"Labels"`
}

func (c *Client) Containers(ctx context.Context) ([]ContainerSummary, error) {
	var out []ContainerSummary
	return out, c.getJSON(ctx, "/containers/json", url.Values{"all": {"1"}}, &out)
}

type ContainerJSON struct {
	ID      string `json:"Id"`
	Name    string `json:"Name"`
	Created string `json:"Created"`
	Image   string `json:"Image"`
	State   struct {
		Status     string `json:"Status"`
		Running    bool   `json:"Running"`
		StartedAt  string `json:"StartedAt"`
		FinishedAt string `json:"FinishedAt"`
		ExitCode   int    `json:"ExitCode"`
		Health     *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	RestartCount int `json:"RestartCount"`
	Config       struct {
		Image  string            `json:"Image"`
		Env    []string          `json:"Env"`
		Cmd    []string          `json:"Cmd"`
		Labels map[string]string `json:"Labels"`
		Tty    bool              `json:"Tty"`
	} `json:"Config"`
	HostConfig struct {
		RestartPolicy struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
	} `json:"HostConfig"`
	Mounts []struct {
		Type        string `json:"Type"`
		Name        string `json:"Name"`
		Source      string `json:"Source"`
		Destination string `json:"Destination"`
		RW          bool   `json:"RW"`
	} `json:"Mounts"`
	NetworkSettings struct {
		Ports    map[string][]struct{ HostIP, HostPort string } `json:"Ports"`
		Networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

func (c *Client) Inspect(ctx context.Context, id string) (ContainerJSON, error) {
	var out ContainerJSON
	return out, c.getJSON(ctx, "/containers/"+url.PathEscape(id)+"/json", nil, &out)
}

func (c *Client) ContainerAction(ctx context.Context, id, action string) error {
	switch action {
	case "start", "stop", "restart":
		q := url.Values{}
		if action != "start" {
			q.Set("t", "20")
		}
		err := c.simple(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/"+action, q, nil)
		var a *APIError
		if errors.As(err, &a) && a.Status == 304 { // already in that state
			return nil
		}
		return err
	}
	return errors.New("unbekannte Aktion")
}

func (c *Client) RemoveContainer(ctx context.Context, id string, force bool) error {
	q := url.Values{"v": {"0"}} // never remove anonymous volumes implicitly
	if force {
		q.Set("force", "1")
	}
	return c.simple(ctx, http.MethodDelete, "/containers/"+url.PathEscape(id), q, nil)
}

type ContainerStats struct {
	CPUPercent float64 `json:"cpu"`
	MemUsage   uint64  `json:"mem"`
	MemLimit   uint64  `json:"memLimit"`
	NetRx      uint64  `json:"netRx"`
	NetTx      uint64  `json:"netTx"`
	BlkRead    uint64  `json:"blkRead"`
	BlkWrite   uint64  `json:"blkWrite"`
}

func (c *Client) Stats(ctx context.Context, id string) (ContainerStats, error) {
	var raw struct {
		CPU struct {
			Usage struct {
				Total uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			System uint64 `json:"system_cpu_usage"`
			Online int    `json:"online_cpus"`
		} `json:"cpu_stats"`
		Pre struct {
			Usage struct {
				Total uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			System uint64 `json:"system_cpu_usage"`
		} `json:"precpu_stats"`
		Mem struct {
			Usage uint64            `json:"usage"`
			Limit uint64            `json:"limit"`
			Stats map[string]uint64 `json:"stats"`
		} `json:"memory_stats"`
		Networks map[string]struct {
			Rx uint64 `json:"rx_bytes"`
			Tx uint64 `json:"tx_bytes"`
		} `json:"networks"`
		Blk struct {
			Entries []struct {
				Op    string `json:"op"`
				Value uint64 `json:"value"`
			} `json:"io_service_bytes_recursive"`
		} `json:"blkio_stats"`
	}
	err := c.getJSON(ctx, "/containers/"+url.PathEscape(id)+"/stats", url.Values{"stream": {"0"}}, &raw)
	if err != nil {
		return ContainerStats{}, err
	}
	s := ContainerStats{MemLimit: raw.Mem.Limit, MemUsage: raw.Mem.Usage}
	if inactive, ok := raw.Mem.Stats["inactive_file"]; ok && inactive < s.MemUsage {
		s.MemUsage -= inactive
	}
	cpuD := float64(raw.CPU.Usage.Total) - float64(raw.Pre.Usage.Total)
	sysD := float64(raw.CPU.System) - float64(raw.Pre.System)
	if cpuD > 0 && sysD > 0 {
		n := raw.CPU.Online
		if n == 0 {
			n = 1
		}
		s.CPUPercent = float64(int(cpuD/sysD*float64(n)*1000)) / 10
	}
	for _, n := range raw.Networks {
		s.NetRx += n.Rx
		s.NetTx += n.Tx
	}
	for _, e := range raw.Blk.Entries {
		switch strings.ToLower(e.Op) {
		case "read":
			s.BlkRead += e.Value
		case "write":
			s.BlkWrite += e.Value
		}
	}
	return s, nil
}

// Logs streams log lines to fn until ctx is done (follow) or the log ends.
func (c *Client) Logs(ctx context.Context, id string, tail int, follow bool, fn func(stream, line string) error) error {
	return c.LogsSince(ctx, id, tail, "", follow, fn)
}

// LogsSince is Logs for lines from since on (a Unix time with fraction; "" = all).
func (c *Client) LogsSince(ctx context.Context, id string, tail int, since string, follow bool, fn func(stream, line string) error) error {
	info, err := c.Inspect(ctx, id)
	if err != nil {
		return err
	}
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "timestamps": {"1"}, "tail": {fmt.Sprint(tail)}}
	if follow {
		q.Set("follow", "1")
	}
	if since != "" {
		q.Set("since", since)
		q.Set("tail", "all")
	}
	resp, err := c.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/logs", q, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if info.Config.Tty {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			if err := fn("stdout", sc.Text()); err != nil {
				return err
			}
		}
		return sc.Err()
	}
	// multiplexed stream: 8-byte header [stream,0,0,0,size(4)]
	hdr := make([]byte, 8)
	for {
		if _, err := io.ReadFull(resp.Body, hdr); err != nil {
			if errors.Is(err, io.EOF) || ctx.Err() != nil {
				return nil
			}
			return err
		}
		n := binary.BigEndian.Uint32(hdr[4:])
		if n > 4<<20 {
			return errors.New("log frame too large")
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(resp.Body, buf); err != nil {
			return nil
		}
		stream := "stdout"
		if hdr[0] == 2 {
			stream = "stderr"
		}
		for _, l := range strings.Split(strings.TrimRight(string(buf), "\n"), "\n") {
			if err := fn(stream, l); err != nil {
				return err
			}
		}
	}
}

// ---- images ----

type Image struct {
	ID          string   `json:"Id"`
	RepoTags    []string `json:"RepoTags"`
	RepoDigests []string `json:"RepoDigests"`
	Created     int64    `json:"Created"`
	Size        int64    `json:"Size"`
	Containers  int64    `json:"Containers"`
}

func (c *Client) Images(ctx context.Context) ([]Image, error) {
	var out []Image
	return out, c.getJSON(ctx, "/images/json", nil, &out)
}

func (c *Client) RemoveImage(ctx context.Context, id string) error {
	// never force: an image in use by a container must not be removed
	return c.simple(ctx, http.MethodDelete, "/images/"+url.PathEscape(id), nil, nil)
}

// Pull pulls an image and reports coarse progress lines.
func (c *Client) Pull(ctx context.Context, ref string, progress func(string)) error {
	return c.PullProgress(ctx, ref, progress, nil)
}

// PullProgress also reports how far the pull is, 0..1: every layer counts the
// same, its download is 70 % of it and unpacking the rest (layers that already
// exist count as done). Layers announce themselves while the pull runs, so the
// value is kept from going back.
func (c *Client) PullProgress(ctx context.Context, ref string, progress func(string), fraction func(float64)) error {
	name, tag := SplitRef(ref)
	resp, err := c.do(ctx, http.MethodPost, "/images/create", url.Values{"fromImage": {name}, "tag": {tag}}, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	var layers pullLayers
	for {
		var m struct {
			Status         string `json:"status"`
			ID             string `json:"id"`
			Error          string `json:"error"`
			ProgressDetail struct {
				Current int64 `json:"current"`
				Total   int64 `json:"total"`
			} `json:"progressDetail"`
		}
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if m.Error != "" {
			return errors.New(m.Error)
		}
		if progress != nil && m.Status != "" && !strings.HasPrefix(m.Status, "Downloading") && !strings.HasPrefix(m.Status, "Extracting") {
			progress(strings.TrimSpace(m.ID + " " + m.Status))
		}
		if fraction != nil {
			if f, ok := layers.see(m.ID, m.Status, m.ProgressDetail.Current, m.ProgressDetail.Total); ok {
				fraction(f)
			}
		}
	}
}

// pullLayers adds up the per-layer messages of a pull into one fraction.
type pullLayers struct {
	done    map[string]float64
	last    float64
	started bool // Docker names every layer first; count only once the work begins
}

func (p *pullLayers) see(id, status string, cur, total int64) (float64, bool) {
	if len(id) != 12 { // layer ids; skip the tag line, "Digest:", "Status:"
		return 0, false
	}
	if p.done == nil {
		p.done = map[string]float64{}
	}
	part := func(f float64) float64 {
		if total > 0 {
			return f * float64(min(cur, total)) / float64(total)
		}
		return 0
	}
	switch {
	case strings.HasPrefix(status, "Pulling fs layer"), strings.HasPrefix(status, "Waiting"):
		p.done[id] = max(p.done[id], 0)
	case strings.HasPrefix(status, "Downloading"):
		p.done[id] = max(p.done[id], part(0.7))
	case strings.HasPrefix(status, "Verifying"), strings.HasPrefix(status, "Download complete"):
		p.done[id] = max(p.done[id], 0.7)
	case strings.HasPrefix(status, "Extracting"):
		p.done[id] = max(p.done[id], 0.7+part(0.3))
	case strings.HasPrefix(status, "Pull complete"), strings.HasPrefix(status, "Already exists"):
		p.done[id] = 1
	default:
		return 0, false
	}
	if !strings.HasPrefix(status, "Pulling fs layer") && !strings.HasPrefix(status, "Waiting") && !strings.HasPrefix(status, "Already exists") {
		p.started = true
	}
	if !p.started {
		return 0, false
	}
	sum := 0.0
	for _, v := range p.done {
		sum += v
	}
	f := max(p.last, sum/float64(len(p.done)))
	if f-p.last < 0.01 && f < 1 {
		return 0, false
	}
	p.last = f
	return f, true
}

// SplitRef splits "repo/name:tag" (or "@sha256:...") into name and tag/digest.
func SplitRef(ref string) (string, string) {
	if i := strings.Index(ref, "@"); i >= 0 {
		return ref[:i], ref[i+1:]
	}
	slash := strings.LastIndex(ref, "/")
	if i := strings.LastIndex(ref, ":"); i > slash {
		return ref[:i], ref[i+1:]
	}
	return ref, "latest"
}

// RemoteDigest asks the engine for the registry manifest digest of ref.
func (c *Client) RemoteDigest(ctx context.Context, ref string) (string, error) {
	var out struct {
		Descriptor struct {
			Digest string `json:"digest"`
		} `json:"Descriptor"`
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := c.getJSON(ctx, "/distribution/"+ref+"/json", nil, &out); err != nil {
		return "", err
	}
	return out.Descriptor.Digest, nil
}

// ImageDigests returns RepoDigests (repo@sha256:...) for a local image reference.
func (c *Client) ImageDigests(ctx context.Context, ref string) ([]string, string, error) {
	var out struct {
		ID          string   `json:"Id"`
		RepoDigests []string `json:"RepoDigests"`
	}
	err := c.getJSON(ctx, "/images/"+ref+"/json", nil, &out)
	return out.RepoDigests, out.ID, err
}

// ---- volumes & networks ----

type Volume struct {
	Name       string            `json:"Name"`
	Driver     string            `json:"Driver"`
	Mountpoint string            `json:"Mountpoint"`
	CreatedAt  string            `json:"CreatedAt"`
	Labels     map[string]string `json:"Labels"`
}

func (c *Client) Volumes(ctx context.Context) ([]Volume, error) {
	var out struct{ Volumes []Volume }
	err := c.getJSON(ctx, "/volumes", nil, &out)
	if out.Volumes == nil {
		out.Volumes = []Volume{}
	}
	return out.Volumes, err
}

func (c *Client) CreateVolume(ctx context.Context, name string) error {
	return c.simple(ctx, http.MethodPost, "/volumes/create", nil, map[string]any{"Name": name, "Labels": map[string]string{"os.aspectra.created": "ui"}})
}

func (c *Client) RemoveVolume(ctx context.Context, name string) error {
	return c.simple(ctx, http.MethodDelete, "/volumes/"+url.PathEscape(name), nil, nil)
}

type Network struct {
	ID         string            `json:"Id"`
	Name       string            `json:"Name"`
	Driver     string            `json:"Driver"`
	Scope      string            `json:"Scope"`
	Internal   bool              `json:"Internal"`
	Labels     map[string]string `json:"Labels"`
	Containers map[string]any    `json:"Containers"`
}

func (c *Client) Networks(ctx context.Context) ([]Network, error) {
	var out []Network
	return out, c.getJSON(ctx, "/networks", nil, &out)
}

func (c *Client) CreateNetwork(ctx context.Context, name string) error {
	return c.simple(ctx, http.MethodPost, "/networks/create", nil, map[string]any{"Name": name, "Driver": "bridge", "Labels": map[string]string{"os.aspectra.created": "ui"}})
}

func (c *Client) RemoveNetwork(ctx context.Context, id string) error {
	return c.simple(ctx, http.MethodDelete, "/networks/"+url.PathEscape(id), nil, nil)
}

// Raw performs a request with the path used as given (no API version
// prefix) and decodes a JSON response into out (if not nil). Used for the
// agent's own endpoints and for passing complete objects through unchanged.
// Stream is Raw for answers that come in pieces: it hands back the open
// response (status already checked). Like Raw, path is taken as it is (no API
// version added). The caller closes the body.
func (c *Client) Stream(ctx context.Context, method, path string, q url.Values) (*http.Response, error) {
	return c.Upload(ctx, method, path, q, nil)
}

// Upload is Stream with a request body (a tar archive).
func (c *Client) Upload(ctx context.Context, method, path string, q url.Values, body io.Reader) (*http.Response, error) {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-tar")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Docker nicht erreichbar: %w", err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var m struct{ Message string }
		json.Unmarshal(b, &m)
		if m.Message == "" {
			m.Message = strings.TrimSpace(string(b))
		}
		return nil, &APIError{Status: resp.StatusCode, Message: m.Message}
	}
	return resp, nil
}

func (c *Client) Raw(ctx context.Context, method, path string, q url.Values, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = strings.NewReader(string(b))
	}
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("Docker nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 400 {
		var m struct{ Message string }
		json.Unmarshal(b, &m)
		if m.Message == "" {
			m.Message = strings.TrimSpace(string(b))
		}
		return &APIError{Status: resp.StatusCode, Message: m.Message}
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

// V is the Docker API version prefix used by this client.
const V = "/v1.44"
