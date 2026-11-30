// hasim runs the simulated Home Assistant of the tests with a small demo home,
// for trying aspectra Home without a real Home Assistant:
//
//	go run ./cmd/hasim -listen :8123 -token <at least 20 characters>
package main

import (
	"flag"
	"log"
	"net/http"

	"aspectra.local/aspectrad/internal/home/hafake"
)

func main() {
	listen := flag.String("listen", ":8123", "address")
	token := flag.String("token", "aspectra-demo-token-0123456789", "long-lived access token to accept")
	flag.Parse()
	ha := hafake.New(*token)
	ha.Demo()
	go ha.Wiggle(nil)
	log.Printf("simulated Home Assistant on %s", *listen)
	log.Fatal(http.ListenAndServe(*listen, ha))
}
