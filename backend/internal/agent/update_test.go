package agent

import (
	"encoding/json"
	"net/url"
	"reflect"
	"testing"
)

func parse(t *testing.T, s string) obj {
	var o obj
	if err := json.Unmarshal([]byte(s), &o); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestCreateBodyKeepsOwnSettingsDropsImageDefaults(t *testing.T) {
	container := parse(t, `{
	  "Id": "0123456789abcdef0123",
	  "Config": {"Hostname": "0123456789ab", "Image": "nginx:1.27",
	    "Env": ["PATH=/usr/bin", "NGINX_VERSION=1.27.0", "MY_SETTING=1"],
	    "Cmd": ["nginx", "-g", "daemon off;"], "Entrypoint": ["/docker-entrypoint.sh"],
	    "Labels": {"maintainer": "NGINX", "com.docker.compose.project": "web", "custom": "x"}},
	  "HostConfig": {"NetworkMode": "web_default", "Binds": ["/srv/www:/usr/share/nginx/html:ro"], "RestartPolicy": {"Name": "unless-stopped"}},
	  "NetworkSettings": {"Networks": {"web_default": {"Aliases": ["0123456789ab", "web"], "IPAMConfig": null, "EndpointID": "x", "IPAddress": "172.20.0.2"}}}
	}`)
	oldImage := parse(t, `{"Config": {"Env": ["PATH=/usr/bin", "NGINX_VERSION=1.27.0"], "Cmd": ["nginx", "-g", "daemon off;"],
	  "Entrypoint": ["/docker-entrypoint.sh"], "Labels": {"maintainer": "NGINX"}}}`)

	b := CreateBody(container, oldImage, "nginx:1.27")
	if !reflect.DeepEqual(b["Env"], []any{"MY_SETTING=1"}) {
		t.Errorf("env: %v (image defaults must go, own settings stay)", b["Env"])
	}
	for _, k := range []string{"Cmd", "Entrypoint", "Hostname"} {
		if _, ok := b[k]; ok {
			t.Errorf("%s should come from the new image", k)
		}
	}
	if l := b["Labels"].(obj); l["maintainer"] != nil || l["com.docker.compose.project"] != "web" || l["custom"] != "x" {
		t.Errorf("labels: %v", l)
	}
	hc := b["HostConfig"].(obj)
	if !reflect.DeepEqual(hc["Binds"], []any{"/srv/www:/usr/share/nginx/html:ro"}) || hc["RestartPolicy"] == nil {
		t.Errorf("host config lost: %v", hc)
	}
	ep := b["NetworkingConfig"].(obj)["EndpointsConfig"].(obj)["web_default"].(obj)
	if !reflect.DeepEqual(ep["Aliases"], []any{"web"}) || ep["EndpointID"] != nil || ep["IPAddress"] != nil {
		t.Errorf("endpoint: %v (old id alias and runtime fields must go)", ep)
	}
}

func TestCreateBodyCustomCommandAndHostNetwork(t *testing.T) {
	container := parse(t, `{"Id": "abc", "Config": {"Hostname": "myhost", "Image": "app", "Cmd": ["serve", "--fast"]},
	  "HostConfig": {"NetworkMode": "host"}, "NetworkSettings": {"Networks": {"host": {}}}}`)
	b := CreateBody(container, parse(t, `{"Config": {"Cmd": ["serve"]}}`), "app:2")
	if !reflect.DeepEqual(b["Cmd"], []any{"serve", "--fast"}) || b["Hostname"] != "myhost" || b["Image"] != "app:2" {
		t.Errorf("custom settings lost: %v", b)
	}
	if _, ok := b["NetworkingConfig"]; ok {
		t.Error("host network must not get endpoint config")
	}
}

func TestAllowedImageEndpoints(t *testing.T) {
	for _, p := range []string{"/v1.44/images/ghcr.io/org/app:1.2/json", "/v1.44/distribution/nginx:1.27/json", "/v1.44/images/sha256:abc/json"} {
		if !Allowed("GET", p, url.Values{}) {
			t.Errorf("%s should be allowed", p)
		}
	}
	for _, p := range []string{"/v1.44/images/x/push", "/v1.44/images/x/tag", "/v1.44/distribution/../json"} {
		if Allowed("POST", p, url.Values{}) || Allowed("GET", p, url.Values{}) {
			t.Errorf("%s must be denied", p)
		}
	}
}
