package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"cerberus/internal/api"
	"cerberus/internal/stream/store"
)

func main() {
	var (
		configFile = flag.String("config", "", "path to YAML or JSON camera config file to load on startup")
		demo       = flag.Bool("demo", false, "seed demo cameras pointing to the local test-camera simulator (dev only)")
		measures   = flag.Bool("measures", false, "display real-time latency measurements in server console")
		addr       = flag.String("addr", ":8080", "HTTP listen address (use :8443 with TLS)")
		tlsCert    = flag.String("tls-cert", "", "path to TLS certificate PEM file (enables HTTPS when set together with -tls-key)")
		tlsKey     = flag.String("tls-key", "", "path to TLS private key PEM file")
	)
	flag.Parse()

	fmt.Println("CERBERUS Video Wall Server starting...")

	st := store.NewStore()

	// --config: load cameras from a YAML or JSON file at startup.
	// This is the production path: no cameras are hardcoded in this binary.
	if *configFile != "" {
		data, err := os.ReadFile(*configFile)
		if err != nil {
			log.Fatalf("Cannot read config file %q: %v", *configFile, err)
		}
		ext := strings.ToLower(filepath.Ext(*configFile))
		var n int
		switch ext {
		case ".yaml", ".yml":
			n, err = st.ImportYAML(data)
		case ".json":
			n, err = st.ImportJSON(data)
		default:
			log.Fatalf("Unsupported config file format %q – use .yaml or .json", ext)
		}
		if err != nil {
			log.Fatalf("Failed to load config %q: %v", *configFile, err)
		}
		st.SetPersistPath(*configFile)
		fmt.Printf("  Loaded %d camera(s) from %s (auto-save enabled)\n", n, *configFile)
	}

	// If no config flag and not demo, check for default cameras.yaml in current directory
	if *configFile == "" && !*demo {
		defaultConfig := "cameras.yaml"
		if data, err := os.ReadFile(defaultConfig); err == nil {
			n, err := st.ImportYAML(data)
			if err == nil {
				st.SetPersistPath(defaultConfig)
				fmt.Printf("  Loaded %d camera(s) from default %s (auto-save enabled)\n", n, defaultConfig)
			}
		} else {
			// Set default persist path so cameras added via UI survive restarts
			st.SetPersistPath(defaultConfig)
			fmt.Printf("  No config loaded. New cameras will auto-save to %s\n", defaultConfig)
			fmt.Println("  Add cameras via the UI or use:")
			fmt.Println("    -config cameras.yaml   load from a config file")
			fmt.Println("    -demo                  inject synthetic test cameras (dev only)")
		}
	}

	// --demo: inject synthetic cameras that point to the local test-camera
	// simulator (go run ./cmd/test-camera). Only useful during development.
	if *demo {
		// Automatically allow loopback in demo mode so SSRF protection does not reject localhost cameras.
		_ = os.Setenv("CERBERUS_ALLOW_LOOPBACK", "true")

		fmt.Println("  ⚠  Demo mode: cameras point to local test-camera server.")
		fmt.Println("     Run  go run ./cmd/test-camera  in a second terminal for live frames.")
		seeds := []store.StreamConfig{
			{Name: "Main Entrance (MJPEG)", URL: "http://localhost:9101/mjpeg", Protocol: store.ProtocolMJPEG, Enabled: true, Tags: []string{"entrance", "exterior"}},
			{Name: "Lobby East (MJPEG)", URL: "http://localhost:9102/mjpeg", Protocol: store.ProtocolMJPEG, Enabled: true, Tags: []string{"lobby", "indoor"}},
			{Name: "Parking North (MJPEG)", URL: "http://localhost:9103/mjpeg", Protocol: store.ProtocolMJPEG, Enabled: true, Tags: []string{"parking", "exterior"}},
			{Name: "Server Room (MJPEG)", URL: "http://localhost:9104/mjpeg", Protocol: store.ProtocolMJPEG, Enabled: true, Tags: []string{"server-room", "restricted"}},
		}
		for _, cfg := range seeds {
			if _, err := st.Add(cfg); err != nil {
				log.Printf("  ⚠  Failed to seed demo camera %s: %v", cfg.Name, err)
			}
		}
	}

	server := api.NewServer(st)
	if *measures {
		server.SetMeasures(true)
		fmt.Println("  ⚡ Latency measurement telemetry ENABLED (reporting to console every 2s)")
	}

	// Opens every enabled camera and starts evaluating recording schedules.
	server.Start()
	defer server.Close()

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           server,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if *tlsCert != "" && *tlsKey != "" {
			fmt.Printf("[TLS] Listening for API requests on https://localhost%s\n", *addr)
			if err := httpServer.ListenAndServeTLS(*tlsCert, *tlsKey); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("Server failed to start (TLS): %v", err)
			}
		} else {
			fmt.Printf("[HTTP] Listening for API requests on http://localhost%s (no TLS — pass -tls-cert/-tls-key to enable HTTPS)\n", *addr)
			if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("Server failed to start: %v", err)
			}
		}
	}()

	// Camera connections and open recordings need to be closed down properly,
	// otherwise the last clip of every session is left truncated.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	fmt.Println("\nShutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}

