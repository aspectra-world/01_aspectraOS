package api

import (
	"strings"
	"testing"

	"aspectra.local/aspectrad/internal/docker"
)

func TestStartOrder(t *testing.T) {
	c := func(name, deps string) docker.ContainerSummary {
		return docker.ContainerSummary{ID: name, Labels: map[string]string{"com.docker.compose.project": "p", "com.docker.compose.service": name, "com.docker.compose.depends_on": deps}}
	}
	got := []string{}
	for _, x := range startOrder([]docker.ContainerSummary{c("web", "app:service_started:false"), c("app", "db:service_healthy:true,cache:service_started:false"), c("db", ""), c("cache", "web:x:false")}) {
		got = append(got, x.ID)
	}
	if strings.Join(got, " ") != "db cache app web" { // the circle cache → web is cut, not followed for ever
		t.Error(got)
	}
}
