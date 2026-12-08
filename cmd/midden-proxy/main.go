package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type metrics struct {
	Requests atomic.Uint64
	Errors   atomic.Uint64
	Bytes    atomic.Int64
}

func validLoopbackAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("listen address must be host:port")
	}
	host = strings.Trim(host, "[]")
	if !strings.EqualFold(host, "localhost") {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("proxy must listen only on loopback")
		}
	}
	return nil
}

func targetURL(raw string) (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return nil, fmt.Errorf("proxy target must be an http or https URL")
	}
	if target.User != nil {
		return nil, fmt.Errorf("proxy target must not contain credentials")
	}
	return target, nil
}

func proxyHandler(target *url.URL, timeout time.Duration, metrics *metrics) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(target)
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	proxy.Transport = transport
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		metrics.Errors.Add(1)
		http.Error(w, "upstream proxy request failed", http.StatusBadGateway)
		_ = err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/midden/status":
			respond(w, map[string]any{
				"status":       "beta",
				"requests":     metrics.Requests.Load(),
				"errors":       metrics.Errors.Load(),
				"bytes":        metrics.Bytes.Load(),
				"target":       target.Redacted(),
				"core_traffic": "separate",
			})
			return
		}
		metrics.Requests.Add(1)
		wrapped := &byteCountingWriter{ResponseWriter: w, metrics: metrics}
		proxy.ServeHTTP(wrapped, r)
	})
}

type byteCountingWriter struct {
	http.ResponseWriter
	metrics *metrics
}

func (w *byteCountingWriter) Write(raw []byte) (int, error) {
	n, err := w.ResponseWriter.Write(raw)
	w.metrics.Bytes.Add(int64(n))
	return n, err
}

func respond(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8088", "loopback listen address")
	targetRaw := flag.String("target", "", "http or https upstream target")
	timeout := flag.Duration("timeout", 30*time.Second, "upstream timeout")
	flag.Parse()
	if err := validLoopbackAddress(*listen); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	target, err := targetURL(*targetRaw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	server := &http.Server{
		Addr:              *listen,
		Handler:           proxyHandler(target, *timeout, &metrics{}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Printf("midden proxy beta listening on http://%s\n", listener.Addr())
	err = server.Serve(listener)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
