package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/kayiik/midden/internal/proxy"
)

var version = "0.0.0-dev"

type (
	metrics         = proxy.Metrics
	telemetryEntry  = proxy.TelemetryEntry
	telemetryLogger = proxy.TelemetryLogger
	loadedPack      = proxy.LoadedPack
)

func loadPack(path string) (*loadedPack, error) { return proxy.LoadPack(path) }
func validLoopbackAddress(address string) error { return proxy.ValidLoopbackAddress(address) }
func targetURL(raw string) (*url.URL, error)    { return proxy.TargetURL(raw) }
func proxyHandler(target *url.URL, timeout time.Duration, m *metrics) http.Handler {
	return proxyHandlerWithOptions(target, timeout, m, nil, nil)
}

func proxyHandlerWithOptions(
	target *url.URL,
	timeout time.Duration,
	m *metrics,
	pack *loadedPack,
	logger *telemetryLogger,
) http.Handler {
	return proxy.NewHandler(proxy.Options{
		Version: version,
		Target:  target,
		Timeout: timeout,
		Metrics: m,
		Pack:    pack,
		Logger:  logger,
	})
}

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	listen := flag.String("listen", "127.0.0.1:8088", "loopback listen address")
	targetRaw := flag.String("target", "", "http or https upstream target")
	timeout := flag.Duration("timeout", 30*time.Second, "upstream dial, TLS handshake and response-header timeout")
	packPath := flag.String("pack", "", "optional verified midden.context-pack/v1 JSON to inject")
	logPath := flag.String("log", "", "optional JSONL file for sanitized request/latency telemetry")
	flag.Parse()
	if *showVersion {
		fmt.Printf("midden-proxy %s\n", version)
		return
	}
	if err := validLoopbackAddress(*listen); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	target, err := targetURL(*targetRaw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	pack, err := loadPack(*packPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	var logger *telemetryLogger
	if strings.TrimSpace(*logPath) != "" {
		logger = &telemetryLogger{Path: strings.TrimSpace(*logPath)}
	}
	server := &http.Server{
		Addr:              *listen,
		Handler:           proxyHandlerWithOptions(target, *timeout, &metrics{}, pack, logger),
		ReadHeaderTimeout: 10 * time.Second,
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Printf("midden-proxy %s listening on http://%s\n", version, listener.Addr())
	err = server.Serve(listener)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
