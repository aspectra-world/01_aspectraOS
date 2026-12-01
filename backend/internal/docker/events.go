package docker

import (
	"context"
	"encoding/json"
	"net/url"
)

// ContainerEvent is one line of Docker's event stream (containers only).
type ContainerEvent struct {
	Action string `json:"Action"` // die, kill, stop, health_status: unhealthy, start …
	Actor  struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"`
	} `json:"Actor"`
	Time int64 `json:"time"`
}

// Events follows the engine's container events until ctx ends or the stream breaks.
func (c *Client) Events(ctx context.Context, fn func(ContainerEvent)) error {
	f, _ := json.Marshal(map[string][]string{"type": {"container"}, "event": {"die", "kill", "stop", "health_status"}})
	resp, err := c.do(ctx, "GET", "/events", url.Values{"filters": {string(f)}}, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	for {
		var e ContainerEvent
		if err := dec.Decode(&e); err != nil {
			return err
		}
		fn(e)
	}
}
