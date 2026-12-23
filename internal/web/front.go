package web

import (
	"context"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

// Front keeps the address open while what answers behind it is replaced, so a change of
// the settings never shows as an error in the browser.
type Front struct {
	behind atomic.Pointer[http.Handler]
}

// Use puts another handler behind the address.
func (f *Front) Use(h http.Handler) { f.behind.Store(&h) }

func (f *Front) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h := f.behind.Load(); h != nil {
		(*h).ServeHTTP(w, r)
		return
	}
	http.Error(w, "Chowkidar is starting.", http.StatusServiceUnavailable)
}

// Run serves until ctx ends.
func (f *Front) Run(ctx context.Context, address string) error {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if srv.Shutdown(stop) != nil {
			return srv.Close() // someone's browser holds on; that is no fault
		}
		return nil
	}
}
