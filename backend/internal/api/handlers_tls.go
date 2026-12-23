package api

import (
	"context"
	"net/http"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/tlsmgr"
)

func (s *Server) tlsStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.TLS.Status())
}

func (s *Server) tlsConfigure(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in tlsmgr.Config
	if err := decode(r, &in); err != nil {
		return err
	}
	st, err := s.TLS.Configure(in)
	s.Audit.Record(user(sess), "tls.configure", in.Mode, err, in.Domain)
	if err != nil {
		return bad(err.Error())
	}
	go s.Apps.RefreshCerts(context.Background())
	return ok(w, st)
}

func (s *Server) tlsUpload(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Cert, Key string }
	if err := decode(r, &in); err != nil {
		return err
	}
	ci, err := s.TLS.SetCustom(in.Cert, in.Key)
	s.Audit.Record(user(sess), "tls.upload", "", err, "") // never the key
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, ci)
}

// tlsCA hands out the public certificate of aspectraOS' own CA, without login,
// so a phone or tablet can install it before it signs in.
func (s *Server) tlsCA(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	b, err := s.TLS.CAPEM()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="aspectraOS-CA.crt"`)
	w.Write(b)
	return nil
}
