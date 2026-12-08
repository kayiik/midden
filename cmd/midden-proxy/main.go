package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const contextPackSchema = "midden.context-pack/v1"

var version = "0.0.0-dev"

type metrics struct {
	Requests     atomic.Uint64
	Errors       atomic.Uint64
	Bytes        atomic.Int64
	PackInjected atomic.Uint64
}

type telemetryEntry struct {
	Timestamp     string `json:"timestamp"`
	Method        string `json:"method"`
	Path          string `json:"path"`
	Status        int    `json:"status"`
	LatencyMS     int64  `json:"latency_ms"`
	RequestBytes  int64  `json:"request_bytes"`
	ResponseBytes int64  `json:"response_bytes"`
	PackInjected  bool   `json:"pack_injected"`
	PackTokens    int64  `json:"pack_tokens,omitempty"`
}

type telemetryLogger struct {
	mu   sync.Mutex
	path string
}

func (l *telemetryLogger) Record(entry telemetryEntry) {
	if l == nil || l.path == "" {
		return
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	raw = append(raw, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	_, _ = file.Write(raw)
	_ = file.Close()
}

type loadedPack struct {
	Schema          string
	Collection      string
	EstimatedTokens int64
	SystemPrompt    string
}

type packFile struct {
	Schema          string `json:"schema"`
	Collection      string `json:"collection"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	Records         []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"records"`
}

func loadPack(path string) (*loadedPack, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read context pack: %w", err)
	}
	var manifest packFile
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("parse context pack: %w", err)
	}
	if manifest.Schema != contextPackSchema {
		return nil, fmt.Errorf("unsupported context pack schema: %s", manifest.Schema)
	}
	var lines []string
	lines = append(lines, fmt.Sprintf("Midden verified context pack (%s):", manifest.Collection))
	for _, rec := range manifest.Records {
		lines = append(lines, fmt.Sprintf("[%s] %s", rec.ID, rec.Text))
	}
	return &loadedPack{
		Schema:          manifest.Schema,
		Collection:      manifest.Collection,
		EstimatedTokens: manifest.EstimatedTokens,
		SystemPrompt:    strings.Join(lines, "\n"),
	}, nil
}

func injectPackIntoBody(raw []byte, pack *loadedPack) ([]byte, bool) {
	if pack == nil || len(raw) == 0 {
		return raw, false
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return raw, false
	}
	msgs, ok := payload["messages"].([]any)
	if !ok {
		return raw, false
	}
	injected := make([]any, 0, len(msgs)+1)
	injected = append(injected, map[string]any{
		"role":    "system",
		"content": pack.SystemPrompt,
	})
	injected = append(injected, msgs...)
	payload["messages"] = injected
	updated, err := json.Marshal(payload)
	if err != nil {
		return raw, false
	}
	return updated, true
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
		m.Errors.Add(1)
		http.Error(w, "upstream proxy request failed", http.StatusBadGateway)
		_ = err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/midden/status":
			status := map[string]any{
				"status":        "beta",
				"version":       version,
				"requests":      m.Requests.Load(),
				"errors":        m.Errors.Load(),
				"bytes":         m.Bytes.Load(),
				"pack_injected": m.PackInjected.Load(),
				"target":        target.Redacted(),
				"core_traffic":  "separate",
			}
			if pack != nil {
				status["pack_collection"] = pack.Collection
				status["pack_tokens"] = pack.EstimatedTokens
			}
			respond(w, status)
			return
		}
		started := time.Now()
		m.Requests.Add(1)
		var reqBytes int64
		injected := false
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
			_ = r.Body.Close()
			if err == nil {
				if pack != nil && strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
					raw, injected = injectPackIntoBody(raw, pack)
					if injected {
						m.PackInjected.Add(1)
					}
				}
				reqBytes = int64(len(raw))
				r.Body = io.NopCloser(bytes.NewReader(raw))
				r.ContentLength = reqBytes
				r.Header.Del("Content-Length")
			}
		}
		wrapped := &byteCountingWriter{ResponseWriter: w, metrics: m, status: http.StatusOK}
		proxy.ServeHTTP(wrapped, r)
		var packTokens int64
		if injected && pack != nil {
			packTokens = pack.EstimatedTokens
		}
		logger.Record(telemetryEntry{
			Timestamp:     started.UTC().Format(time.RFC3339Nano),
			Method:        r.Method,
			Path:          r.URL.Path,
			Status:        wrapped.status,
			LatencyMS:     time.Since(started).Milliseconds(),
			RequestBytes:  reqBytes,
			ResponseBytes: wrapped.written,
			PackInjected:  injected,
			PackTokens:    packTokens,
		})
	})
}

type byteCountingWriter struct {
	http.ResponseWriter
	metrics *metrics
	status  int
	written int64
}

func (w *byteCountingWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *byteCountingWriter) Write(raw []byte) (int, error) {
	n, err := w.ResponseWriter.Write(raw)
	w.written += int64(n)
	w.metrics.Bytes.Add(int64(n))
	return n, err
}

func respond(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	listen := flag.String("listen", "127.0.0.1:8088", "loopback listen address")
	targetRaw := flag.String("target", "", "http or https upstream target")
	timeout := flag.Duration("timeout", 30*time.Second, "upstream timeout")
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
		logger = &telemetryLogger{path: strings.TrimSpace(*logPath)}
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
