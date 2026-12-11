// Package main starts the File Storing Service.
package main

import (
	"log"

	"github.com/salvsens/kpo_hws/hw3/internal/httpserver"
)

// main starts the Store HTTP server.
func main() {
	if err := httpserver.Run("127.0.0.1:8081", httpserver.NewMux()); err != nil {
		log.Fatal(err)
	}
}
