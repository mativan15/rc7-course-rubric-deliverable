package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"adaptivelb/internal/config"
	"adaptivelb/internal/server"
)

func main() {
	configPath := flag.String("config", "", "path to JSON configuration file")
	flag.Parse()
	if strings.TrimSpace(*configPath) == "" {
		log.Printf("error: -config flag is required")
		os.Exit(1)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Printf("error: %v", err)
		os.Exit(1)
	}
	log.Printf("configuration loaded successfully from %s", *configPath)

	srv, err := server.New(cfg)
	if err != nil {
		log.Printf("error: %v", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := srv.Start(ctx); err != nil {
		log.Printf("error: %v", err)
		os.Exit(1)
	}
}
