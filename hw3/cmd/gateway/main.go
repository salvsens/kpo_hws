// Package main starts the API Gateway.
package main

import (
	"cmp"
	"log"
	"os"

	"github.com/salvsens/kpo_hws/hw3/internal/gateway"
	"github.com/salvsens/kpo_hws/hw3/internal/httpserver"
)

func main() {
	storeURL := cmp.Or(os.Getenv("STORE_URL"), "http://127.0.0.1:8081")
	analyzeURL := cmp.Or(os.Getenv("ANALYZE_URL"), "http://127.0.0.1:8082")
	gw, err := gateway.New(storeURL, analyzeURL, nil)
	if err != nil {
		log.Fatal(err)
	}
	mux := httpserver.NewMux()
	gw.RegisterRoutes(mux)
	if err := httpserver.Run("127.0.0.1:8080", mux); err != nil {
		log.Fatal(err)
	}
}
