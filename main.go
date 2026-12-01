package main

import (
	"context"
	"log"

	"Gossipz.BZ/internal/app"
	"Gossipz.BZ/internal/config"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg := config.Load()

	application, err := app.New(context.Background(), cfg)
	if err != nil {
		return err
	}
	defer application.Close()

	log.Printf("listening on %s", application.Server.Addr)
	return application.Server.ListenAndServe()
}