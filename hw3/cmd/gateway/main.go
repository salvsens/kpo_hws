// Package main starts the API Gateway.
package main

import (
	"log"

	"github.com/salvsens/kpo_hws/hw3/internal/httpserver"
)

// main starts the Gateway HTTP server.
func main() {
	if err := httpserver.Run("127.0.0.1:8080", httpserver.NewMux()); err != nil {
		log.Fatal(err)
	}
}
