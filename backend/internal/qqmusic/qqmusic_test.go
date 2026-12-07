package qqmusic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPayloadEnrichesCoversAndCaches(t *testing.T) {
	var reportCalls atomic.Int64
	var coverCalls atomic.Int64

	mux := http.NewServeMux()
	mux.HandleFunc("/me/report", func(w http.ResponseWriter, r *http.Request) {
		reportCalls.Add(1)
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"monthData": {
				"topSong": [{"songMid": "m1", "songName": "A"}],
				"topDataList": [{
					"favSongMid": "m2",
					"repeatSong": {"songMid": "m3", "songName": "B"}
				}]
			}
		}`))
	})
	mux.HandleFunc("/cgi-bin/musicu.fcg", func(w http.ResponseWriter, r *http.Request) {
		coverCalls.Add(1)
		if got := r.Header.Get("Referer"); got != "https://y.qq.com/" {
			t.Errorf("Referer = %q", got)
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("User-Agent is empty")
		}

		var query struct {
			Req struct {
				Param struct {
					SongMid string `json:"song_mid"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.Unmarshal([]byte(r.URL.Query().Get("data")), &query); err != nil {
			t.Errorf("decode cover query: %v", err)
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"req": {"data": {"track_info": {"album": {"mid": "album-` +
			query.Req.Param.SongMid + `"}}}}
		}`))
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	service := newService(
		"test-key",
		server.Client(),
		server.URL+"/me/report",
		server.URL+"/cgi-bin/musicu.fcg",
	)

	body := service.Payload(context.Background())
	if len(body) == 0 {
		t.Fatal("Payload returned nil")
	}

	var report map[string]any
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if updatedAt, ok := report["updatedAt"].(float64); !ok || updatedAt <= 0 {
		t.Fatalf("updatedAt = %#v", report["updatedAt"])
	}

	monthData, ok := report["monthData"].(map[string]any)
	if !ok {
		t.Fatalf("monthData = %#v", report["monthData"])
	}

	topSong := monthData["topSong"].([]any)
	song := topSong[0].(map[string]any)
	if got, want := song["cover"], "https://y.gtimg.cn/music/photo_new/T002R300x300M000album-m1.jpg"; got != want {
		t.Errorf("topSong cover = %v, want %v", got, want)
	}

	topData := monthData["topDataList"].([]any)
	entry := topData[0].(map[string]any)
	repeat := entry["repeatSong"].(map[string]any)
	if got, want := repeat["cover"], "https://y.gtimg.cn/music/photo_new/T002R300x300M000album-m3.jpg"; got != want {
		t.Errorf("repeatSong cover = %v, want %v", got, want)
	}
	if got, want := entry["favSongCover"], "https://y.gtimg.cn/music/photo_new/T002R300x300M000album-m2.jpg"; got != want {
		t.Errorf("favSongCover = %v, want %v", got, want)
	}

	if got := reportCalls.Load(); got != 1 {
		t.Errorf("report calls = %d, want 1", got)
	}
	if got := coverCalls.Load(); got != 3 {
		t.Errorf("cover calls = %d, want 3", got)
	}

	again := service.Payload(context.Background())
	if string(again) != string(body) {
		t.Error("second Payload should return the cached body")
	}
	if got := reportCalls.Load(); got != 1 {
		t.Errorf("report calls after cache hit = %d, want 1", got)
	}
}

func TestPayloadWithoutAPIKey(t *testing.T) {
	service := New("")
	if body := service.Payload(context.Background()); body != nil {
		t.Fatalf("Payload = %s, want nil", body)
	}
}

func TestPayloadUpstreamFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	service := newService("test-key", server.Client(), server.URL, server.URL)
	if body := service.Payload(context.Background()); body != nil {
		t.Fatalf("Payload = %s, want nil", body)
	}
}

func TestPayloadRejectsMissingMonthData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ts": 123}`))
	}))
	defer server.Close()

	service := newService("test-key", server.Client(), server.URL, server.URL)
	if body := service.Payload(context.Background()); body != nil {
		t.Fatalf("Payload = %s, want nil", body)
	}
}
