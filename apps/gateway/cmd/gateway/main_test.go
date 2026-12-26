package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func localListener(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func TestServeReturnsListenerErrors(t *testing.T) {
	ln := localListener(t)
	_ = ln.Close()
	if err := serve(context.Background(), &http.Server{}, ln, time.Second); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("closed listener error = %v", err)
	}
}

func TestServeAlreadyStopping(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := serve(ctx, &http.Server{}, localListener(t), time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestServeDrainsRequests(t *testing.T) {
	for _, tc := range []struct {
		name   string
		grace  time.Duration
		expire bool
	}{
		{"allow response", 4 * time.Second, false},
		{"bound a stalled request", 50 * time.Millisecond, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ln := localListener(t)
			stopCtx, stop := context.WithCancel(context.Background())
			defer stop()
			started := make(chan struct{})
			draining := make(chan struct{})
			release := make(chan struct{})
			canceled := make(chan struct{})
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				select {
				case <-release:
					_, _ = io.WriteString(w, "complete")
				case <-r.Context().Done():
					close(canceled)
				}
			})}
			defer srv.Close()
			srv.RegisterOnShutdown(func() { close(draining) })
			done := make(chan error, 1)
			go func() { done <- serve(stopCtx, srv, ln, tc.grace) }()

			client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 8 * time.Second}
			reply := make(chan string, 1)
			go func() {
				resp, err := client.Get("http://" + ln.Addr().String())
				if err != nil {
					reply <- "disconnected"
					return
				}
				defer resp.Body.Close()
				body, err := io.ReadAll(resp.Body)
				if err != nil || resp.StatusCode != http.StatusOK {
					reply <- "incomplete"
					return
				}
				reply <- string(body)
			}()
			waitFor := func(signal <-chan struct{}, event string) {
				t.Helper()
				select {
				case <-signal:
				case <-time.After(6 * time.Second):
					t.Fatalf("timeout waiting for %s", event)
				}
			}
			waitFor(started, "handler")
			stop()
			waitFor(draining, "shutdown")
			if !tc.expire {
				select {
				case <-canceled:
					t.Fatal("in-flight request was canceled on shutdown")
				case err := <-done:
					t.Fatalf("server exited before response, err=%v", err)
				default:
				}
				close(release)
			}
			select {
			case err := <-done:
				if tc.expire {
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("wanted shutdown deadline, got %v", err)
					}
					waitFor(canceled, "handler context cancellation")
				} else if err != nil {
					t.Fatal(err)
				}
			case <-time.After(6 * time.Second):
				t.Fatal("server did not stop")
			}
			select {
			case got := <-reply:
				if tc.expire && got != "disconnected" || !tc.expire && got != "complete" {
					t.Fatalf("unexpected response %q", got)
				}
			case <-time.After(6 * time.Second):
				t.Fatal("client did not return")
			}
		})
	}
}
