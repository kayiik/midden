package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProxyRejectsNonLoopbackAndCredentials(t *testing.T) {
	if err := validLoopbackAddress("127.0.0.1:8088"); err != nil {
		t.Fatal(err)
	}
	if err := validLoopbackAddress("0.0.0.0:8088"); err == nil {
		t.Fatal("proxy accepted a non-loopback listen address")
	}
	if _, err := targetURL("http://user:pass@example.invalid"); err == nil {
		t.Fatal("proxy accepted target credentials")
	}
}

func TestProxyForwardsAndReportsStatus(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("synthetic-upstream"))
	}))
	defer upstream.Close()
	target, err := targetURL(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	metrics := &metrics{}
	proxy := httptest.NewServer(proxyHandler(target, 2e9, metrics))
	defer proxy.Close()

	response, err := http.Get(proxy.URL + "/record")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	status, err := http.Get(proxy.URL + "/midden/status")
	if err != nil {
		t.Fatal(err)
	}
	status.Body.Close()
	if metrics.Requests.Load() != 1 {
		t.Fatalf("proxy did not record one forwarded request: %+v", metrics.Requests.Load())
	}
}
