package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/agent-sandbox/platform/internal/worker"
)

func main() {
	port := os.Getenv("AGENT_WORKER_PORT")
	if port == "" {
		port = "9090"
	}

	workDir := os.Getenv("AGENT_WORKER_WORKDIR")
	if workDir == "" {
		workDir = "/workspace"
	}

	// Ensure workdir exists
	if err := os.MkdirAll(workDir, 0755); err != nil {
		log.Fatalf("Failed to create workdir %s: %v", workDir, err)
	}

	log.Printf("Starting agent-worker on :%s (workdir: %s)", port, workDir)

	handler := worker.NewWorkerHandler(workDir)
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	server := &http.Server{
		Addr:    fmt.Sprintf(":%s", port),
		Handler: mux,
	}

	if err := server.ListenAndServe(); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
