package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/madfam-org/coupler/apps/gateway/internal/auth"
	"github.com/madfam-org/coupler/apps/gateway/internal/registry"
	"github.com/madfam-org/coupler/apps/gateway/internal/server"
)

func main() {
	connectorsDir := server.ConnectorsDir()
	reg, err := registry.LoadFromDir(connectorsDir)
	if err != nil {
		log.Fatalf("load registry: %v", err)
	}
	log.Printf("coupler-gateway: loaded %d tools from %s", len(reg.List()), connectorsDir)

	addr := ":8787"
	if v := os.Getenv("PORT"); v != "" {
		addr = ":" + v
	}

	srv := server.New(reg, auth.NewVerifier(server.AuthRequired()))
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("coupler-gateway listening on %s (auth_required=%v)", addr, server.AuthRequired())
	// Leave five seconds before the pod's default 30-second termination deadline.
	if err := serve(stop, &http.Server{Handler: srv.Handler()}, listener, 25*time.Second); err != nil {
		log.Fatal(err)
	}
}

// Stop accepting connections on termination. Existing requests keep their own
// contexts so a connector can finish and return its result during the drain.
func serve(stop context.Context, srv *http.Server, listener net.Listener, grace time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()

	select {
	case err := <-done:
		return err
	case <-stop.Done():
	}

	drain, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		_ = srv.Close()
		return fmt.Errorf("gateway shutdown: %w", err)
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
