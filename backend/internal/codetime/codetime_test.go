package codetime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPayloadParsesAndCaches(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"label":"CodeTime","message":"30hrs 57mins"}`))
	}))
	defer server.Close()

	service := newService(server.Client(), server.URL, time.Second, time.Minute)

	body := service.Payload(context.Background())
	if len(body) == 0 {
		t.Fatal("Payload returned nil")
	}

	var got payload
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if got.Label != "CodeTime" {
		t.Errorf("label = %q", got.Label)
	}
	if got.Message != "30hrs 57mins" {
		t.Errorf("message = %q", got.Message)
	}
	if got.Seconds == nil || *got.Seconds != 111420 {
		t.Errorf("seconds = %v, want 111420", got.Seconds)
	}

	again := service.Payload(context.Background())
	if string(again) != string(body) {
		t.Error("second Payload should return the cached body")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("upstream calls = %d, want 1", got)
	}
}

func TestPayloadFallsBackToStaleData(t *testing.T) {
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			http.Error(w, "boom", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"label":"CodeTime","message":"2hrs"}`))
	}))
	defer server.Close()

	service := newService(server.Client(), server.URL, time.Second, 30*time.Millisecond)

	first := service.Payload(context.Background())
	if len(first) == 0 {
		t.Fatal("Payload returned nil")
	}

	time.Sleep(50 * time.Millisecond)
	fail.Store(true)

	stale := service.Payload(context.Background())
	if string(stale) != string(first) {
		t.Errorf("stale Payload = %s, want %s", stale, first)
	}
}

func TestPayloadUpstreamFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	service := newService(server.Client(), server.URL, time.Second, time.Minute)
	if body := service.Payload(context.Background()); body != nil {
		t.Fatalf("Payload = %s, want nil", body)
	}
}

func TestPayloadUpstreamTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(`{"message":"2hrs"}`))
	}))
	defer server.Close()

	service := newService(server.Client(), server.URL, 30*time.Millisecond, time.Minute)
	if body := service.Payload(context.Background()); body != nil {
		t.Fatalf("Payload = %s, want nil", body)
	}
}

func TestPayloadConcurrentRequestsShareOneRefresh(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write([]byte(`{"label":"CodeTime","message":"1hr"}`))
	}))
	defer server.Close()

	service := newService(server.Client(), server.URL, time.Second, time.Minute)

	const workers = 10
	var wg sync.WaitGroup
	results := make([][]byte, workers)
	for i := range workers {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			results[index] = service.Payload(context.Background())
		}(i)
	}
	wg.Wait()

	for i, body := range results {
		if len(body) == 0 {
			t.Errorf("worker %d got nil", i)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("upstream calls = %d, want 1", got)
	}
}

func TestParseMessage(t *testing.T) {
	tests := []struct {
		message string
		want    *int64
	}{
		{message: "30hrs 57mins", want: new(int64(111420))},
		{message: "30hrs57mins", want: new(int64(111420))},
		{message: "1 hour 30 mins", want: new(int64(5400))},
		{message: "2h", want: new(int64(7200))},
		{message: "45mins", want: new(int64(2700))},
		{message: "nothing here", want: nil},
		{message: "30hx", want: nil},
	}

	for _, test := range tests {
		got := parseMessage(test.message)
		if test.want == nil {
			if got != nil {
				t.Errorf("parseMessage(%q) = %d, want nil", test.message, *got)
			}
			continue
		}
		if got == nil || *got != *test.want {
			t.Errorf("parseMessage(%q) = %v, want %d", test.message, got, *test.want)
		}
	}
}
