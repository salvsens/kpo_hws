// Package main starts the File Storing Service.
package main

import (
	"cmp"
	"log"
	"os"

	"github.com/salvsens/kpo_hws/hw3/internal/httpserver"
	"github.com/salvsens/kpo_hws/hw3/internal/store"
)

func main() {
	stor, err := store.New(cmp.Or(os.Getenv("STORE_DIR"), "data/store"))
	if err != nil {
		log.Fatal(err)
	}
	mux := httpserver.NewMux()
	stor.RegisterRoutes(mux)
	if err := httpserver.Run("127.0.0.1:8081", mux); err != nil {
		log.Fatal(err)
	}
}
