// Package main starts the File Analysis Service.
package main

import (
	"log"

	"github.com/salvsens/kpo_hws/hw3/internal/httpserver"
)

// main starts the Analyze HTTP server.
func main() {
	if err := httpserver.Run("127.0.0.1:8082", httpserver.NewMux()); err != nil {
		log.Fatal(err)
	}
}
