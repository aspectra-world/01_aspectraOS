package printing

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The Bambu Lab account: signing in (password, then a code from the mail or the
// authenticator), and what the account knows (user id for MQTT, bound printers
// with their access codes). Bambu documents none of this; the routes follow
// OpenBambuAPI and ha-bambulab. The password is never kept; the token is
// stored in the printing database (it lasts about three months).

var (
	bambuAPI = "https://api.bambulab.com"
	bambuWeb = "https://bambulab.com"
)

const defaultTokenLifetime = 90 * 24 * 3600

type CloudAccount struct {
	Token      string `json:"token"`
	UID        string `json:"uid"`
	Account    string `json:"account"`
	ExpiresAt  int64  `json:"expiresAt"`
	SignedInAt int64  `json:"signedInAt"`
}

type CloudDevice struct {
	Serial     string `json:"serial"`
	Name       string `json:"name"`
	Model      string `json:"model"`
	Online     bool   `json:"online"`
	AccessCode string `json:"-"`
}

// CloudError: rejected (wrong password/code), unreachable, expired.
type CloudError struct{ Problem string }

func (e *CloudError) Error() string { return e.Problem }

// SignIn is what a step leads to: done (token), code (mailed), tfa (authenticator).
type SignIn struct {
	Step      string
	Token     string
	ExpiresIn int64
	TFAKey    string
}

type cloudClient struct{ hc *http.Client }

func (c *cloudClient) call(method, url string, body any, token string) (int, map[string]any, http.Header, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(mustJSON(body))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, method, url, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, nil, &CloudError{"unreachable"}
	}
	defer resp.Body.Close()
	var out map[string]any
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	json.Unmarshal(b, &out)
	return resp.StatusCode, out, resp.Header, nil
}

func readLogin(status int, j map[string]any) (SignIn, error) {
	if status == 400 || status == 401 || status == 403 {
		return SignIn{}, &CloudError{"rejected"}
	}
	if status >= 300 || j == nil {
		return SignIn{}, &CloudError{"unreachable"}
	}
	if t := str(j["accessToken"]); t != "" {
		exp := int64(defaultTokenLifetime)
		if e, ok := j["expiresIn"].(float64); ok {
			exp = int64(e)
		}
		return SignIn{Step: "done", Token: t, ExpiresIn: exp}, nil
	}
	if j["loginType"] == "verifyCode" {
		return SignIn{Step: "code"}, nil
	}
	if j["loginType"] == "tfa" && str(j["tfaKey"]) != "" {
		return SignIn{Step: "tfa", TFAKey: str(j["tfaKey"])}, nil
	}
	return SignIn{}, &CloudError{"rejected"}
}

func (c *cloudClient) sendCode(account string) error {
	status, _, _, err := c.call("POST", bambuAPI+"/v1/user-service/user/sendemail/code", map[string]string{"email": account, "type": "codeLogin"}, "")
	if err != nil {
		return err
	}
	if status >= 300 {
		if status < 500 {
			return &CloudError{"rejected"}
		}
		return &CloudError{"unreachable"}
	}
	return nil
}

// signIn with password; accounts without password (Google, Apple) go straight to a mailed code.
func (c *cloudClient) signIn(account, password string) (SignIn, error) {
	if password == "" {
		return SignIn{Step: "code"}, c.sendCode(account)
	}
	status, j, _, err := c.call("POST", bambuAPI+"/v1/user-service/user/login", map[string]string{"account": account, "password": password, "apiError": ""}, "")
	if err != nil {
		return SignIn{}, err
	}
	next, err := readLogin(status, j)
	if err == nil && next.Step == "code" {
		err = c.sendCode(account) // Bambu answers "verifyCode" without sending one
	}
	return next, err
}

func (c *cloudClient) withCode(account, code string) (SignIn, error) {
	status, j, _, err := c.call("POST", bambuAPI+"/v1/user-service/user/login", map[string]string{"account": account, "code": code}, "")
	if err != nil {
		return SignIn{}, err
	}
	return readLogin(status, j)
}

func (c *cloudClient) withTFA(key, code string) (SignIn, error) {
	status, j, h, err := c.call("POST", bambuWeb+"/api/sign-in/tfa", map[string]string{"tfaKey": key, "tfaCode": code}, "")
	if err != nil {
		return SignIn{}, err
	}
	if status == 400 || status == 401 || status == 403 {
		return SignIn{}, &CloudError{"rejected"}
	}
	if status >= 300 {
		return SignIn{}, &CloudError{"unreachable"}
	}
	for _, line := range h.Values("Set-Cookie") {
		if strings.HasPrefix(line, "token=") {
			if t, _, _ := strings.Cut(strings.TrimPrefix(line, "token="), ";"); t != "" {
				return SignIn{Step: "done", Token: t, ExpiresIn: defaultTokenLifetime}, nil
			}
		}
	}
	return readLogin(status, j)
}

func (c *cloudClient) uid(token string) (string, error) {
	status, j, _, err := c.call("GET", bambuAPI+"/v1/design-user-service/my/preference", nil, token)
	if err != nil {
		return "", err
	}
	if status == 401 || status == 403 {
		return "", &CloudError{"expired"}
	}
	switch v := j["uid"].(type) {
	case float64:
		return strconv.FormatInt(int64(v), 10), nil
	case string:
		if v != "" {
			return v, nil
		}
	}
	return "", &CloudError{"unreachable"}
}

func (c *cloudClient) devices(token string) ([]CloudDevice, error) {
	status, j, _, err := c.call("GET", bambuAPI+"/v1/iot-service/api/user/bind", nil, token)
	if err != nil {
		return nil, err
	}
	if status == 401 || status == 403 {
		return nil, &CloudError{"expired"}
	}
	list, ok := j["devices"].([]any)
	if status >= 300 || !ok {
		return nil, &CloudError{"unreachable"}
	}
	out := []CloudDevice{}
	for _, d := range list {
		o, ok := d.(map[string]any)
		if !ok {
			continue
		}
		dev := CloudDevice{Serial: str(o["dev_id"]), Name: str(o["name"]), Model: str(o["dev_product_name"]), Online: o["online"] == true, AccessCode: str(o["dev_access_code"])}
		if dev.Name == "" {
			dev.Name = dev.Serial
		}
		if dev.Model == "" {
			dev.Model = str(o["dev_model_name"])
		}
		out = append(out, dev)
	}
	return out, nil
}

func (s *Service) cloudAccount() *CloudAccount {
	var a CloudAccount
	if !getSetting(s.db, "cloud", &a) || a.Token == "" {
		return nil
	}
	return &a
}
