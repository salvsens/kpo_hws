// Package main starts the File Analysis Service.
package main

import (
	"cmp"
	"log"
	"os"

	"github.com/salvsens/kpo_hws/hw3/internal/analyze"
	"github.com/salvsens/kpo_hws/hw3/internal/httpserver"
)

func main() {
	dir := cmp.Or(os.Getenv("ANALYZE_DIR"), "data/analyze")
	storeURL := cmp.Or(os.Getenv("STORE_URL"), "http://127.0.0.1:8081")
	service, err := analyze.New(dir, storeURL, nil)
	if err != nil {
		log.Fatal(err)
	}
	mux := httpserver.NewMux()
	service.RegisterRoutes(mux)
	if err := httpserver.Run("127.0.0.1:8082", mux); err != nil {
		log.Fatal(err)
	}
}
