package printing

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/jlaffaye/ftp"
)

// The printer's storage over FTPS: port 990, implicit TLS, user "bblp", the
// access code as password. Bambu printers want the TLS session of the control
// connection reused for data connections; the shared session cache does that.

type FTP interface {
	Fetch(ctx context.Context, a Access, job, gcodeFile string) ([]byte, error)
	Upload(ctx context.Context, a Access, path string, data []byte) error
	Timelapses(ctx context.Context, a Access) ([]RemoteVideo, error)
	Stream(ctx context.Context, a Access, name string, w io.Writer) error
}

type RemoteVideo struct {
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	ModifiedAt *int64 `json:"modifiedAt"` // ms
}

type bambuFTP struct{}

var ftpFolders = []string{"/cache/", "/", "/model/", "/data/", "/data/Metadata/"}

const maxPrintFile = 200 << 20

func dialFTP(ctx context.Context, a Access) (*ftp.ServerConn, error) {
	// ServerName makes control and data connection share one session-cache key
	// (otherwise it is "host:port" and differs per data port): the printer only
	// accepts data connections that resume the control connection's TLS session.
	conf := &tls.Config{InsecureSkipVerify: true, ServerName: a.Host, ClientSessionCache: tls.NewLRUClientSessionCache(4), MaxVersion: tls.VersionTLS12} //nolint:gosec // self-signed printer cert, home network only
	c, err := ftp.Dial(fmt.Sprintf("%s:%d", a.Host, a.ftpPort()), ftp.DialWithContext(ctx), ftp.DialWithTimeout(60*time.Second), ftp.DialWithTLS(conf), ftp.DialWithDisabledEPSV(true))
	if err != nil {
		return nil, err
	}
	if err := c.Login("bblp", a.AccessCode); err != nil {
		c.Quit()
		return nil, err
	}
	return c, nil
}

// candidateNames: the file name is not reported directly; like Bambuddy a few
// names built from the job and the plate are tried.
func candidateNames(job, gcodeFile string) []string {
	base := ext3mf.ReplaceAllString(job, "")
	var out []string
	if base != "" {
		out = append(out, base+".gcode.3mf", base+".3mf")
	}
	if m := regexp.MustCompile(`(plate_\d+)\.gcode`).FindStringSubmatch(gcodeFile); m != nil {
		out = append(out, m[1]+".gcode.3mf", m[1]+".3mf")
	}
	return out
}

func (bambuFTP) Fetch(ctx context.Context, a Access, job, gcodeFile string) ([]byte, error) {
	names := candidateNames(job, gcodeFile)
	if len(names) == 0 {
		return nil, nil
	}
	c, err := dialFTP(ctx, a)
	if err != nil {
		return nil, err
	}
	defer c.Quit()
	for _, folder := range ftpFolders {
		entries, err := c.List(folder)
		if err != nil {
			continue // a folder this model does not have
		}
		for _, n := range names {
			for _, e := range entries {
				if e.Type == ftp.EntryTypeFile && e.Name == n && e.Size < maxPrintFile {
					r, err := c.Retr(folder + n)
					if err != nil {
						return nil, err
					}
					b, err := io.ReadAll(io.LimitReader(r, maxPrintFile))
					r.Close()
					return b, err
				}
			}
		}
	}
	return nil, nil
}

func (bambuFTP) Upload(ctx context.Context, a Access, path string, data []byte) error {
	c, err := dialFTP(ctx, a)
	if err != nil {
		return err
	}
	defer c.Quit()
	return c.Stor(path, bytes.NewReader(data))
}

var videoRe = regexp.MustCompile(`(?i)\.(mp4|avi)$`)

func (bambuFTP) Timelapses(ctx context.Context, a Access) ([]RemoteVideo, error) {
	c, err := dialFTP(ctx, a)
	if err != nil {
		return nil, err
	}
	defer c.Quit()
	entries, err := c.List("/timelapse")
	if err != nil {
		return nil, err
	}
	out := []RemoteVideo{}
	for _, e := range entries {
		if e.Type != ftp.EntryTypeFile || !videoRe.MatchString(e.Name) {
			continue
		}
		v := RemoteVideo{Name: e.Name, Size: int64(e.Size)}
		if !e.Time.IsZero() {
			ms := e.Time.UnixMilli()
			v.ModifiedAt = &ms
		}
		out = append(out, v)
	}
	return out, nil
}

func (bambuFTP) Stream(ctx context.Context, a Access, name string, w io.Writer) error {
	if strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("ungültiger Name")
	}
	c, err := dialFTP(ctx, a)
	if err != nil {
		return err
	}
	defer c.Quit()
	r, err := c.Retr("/timelapse/" + name)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(w, r)
	return err
}
