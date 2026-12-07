// Package qqmusic 代理 QQ 音乐月度听歌报告，并补全专辑封面。
//
// 上游 a.y.qq.com 需要 Bearer 密钥，且不面向浏览器调用；u.y.qq.com 的封面
// 查询要求 Referer。所有上游请求都只在这里发生，密钥不会进入前端。
package qqmusic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultReportURL = "https://a.y.qq.com/me/report"
	defaultCoverURL  = "https://u.y.qq.com/cgi-bin/musicu.fcg"

	reportTimeout = 4 * time.Second
	coverTimeout  = 2500 * time.Millisecond
	// 封面只是锦上添花，最多等这么久就把报告先返回；其余封面在后台补进缓存。
	coverBudget = 600 * time.Millisecond

	// 报告变化很慢，10 分钟内直接复用，避免频繁打上游触发限流。
	cacheTTL = 10 * time.Minute

	clientTimeout = 15 * time.Second
	maxReportSize = 8 << 20
	maxCoverSize  = 1 << 20

	coverWorkers = 6

	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124 Safari/537.36"
)

const reportRequestBody = `{"params":{"timeKey":"m"},"comm":{"skill_version":"0.0.3"}}`

type coverEntry struct {
	url string
}

// Service 持有报告缓存、封面缓存和上游客户端。
// 所有字段在并发请求下安全共享。
type Service struct {
	apiKey    string
	client    *http.Client
	reportURL string
	coverURL  string

	mu        sync.RWMutex
	body      []byte
	fetchedAt time.Time

	coverMu sync.RWMutex
	covers  map[string]coverEntry

	refreshMu sync.Mutex
	refreshCh chan struct{}
}

// New 使用默认上游地址创建服务。apiKey 为空时 Payload 永远返回 nil。
func New(apiKey string) *Service {
	return newService(
		apiKey,
		&http.Client{Timeout: clientTimeout},
		defaultReportURL,
		defaultCoverURL,
	)
}

func newService(apiKey string, client *http.Client, reportURL, coverURL string) *Service {
	if client == nil {
		client = &http.Client{Timeout: clientTimeout}
	}
	return &Service{
		apiKey:    apiKey,
		client:    client,
		reportURL: reportURL,
		coverURL:  coverURL,
		covers:    make(map[string]coverEntry),
	}
}

// Payload 返回可直接写给浏览器的 JSON。
//
// 缓存新鲜时直接命中；有旧数据时先返回旧数据并在后台刷新；
// 从来没有成功过时才阻塞等一次上游（受 reportTimeout 限制）。
// 返回 nil 表示上游不可用或未配置密钥。
func (s *Service) Payload(ctx context.Context) []byte {
	if s.apiKey == "" {
		return nil
	}

	body, fetchedAt, ok := s.snapshot()
	if ok && time.Since(fetchedAt) < cacheTTL {
		return body
	}
	if ok {
		s.startRefresh()
		return body
	}

	ch := s.startRefresh()
	select {
	case <-ch:
	case <-ctx.Done():
		return nil
	}

	body, _, ok = s.snapshot()
	if !ok {
		return nil
	}
	return body
}

func (s *Service) snapshot() ([]byte, time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.body) == 0 {
		return nil, time.Time{}, false
	}
	return s.body, s.fetchedAt, true
}

// startRefresh 启动一次后台刷新；已有请求在飞时复用同一个 channel。
func (s *Service) startRefresh() <-chan struct{} {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if s.refreshCh != nil {
		return s.refreshCh
	}

	ch := make(chan struct{})
	s.refreshCh = ch
	go func() {
		defer func() {
			s.refreshMu.Lock()
			if s.refreshCh == ch {
				s.refreshCh = nil
			}
			s.refreshMu.Unlock()
			close(ch)
		}()

		body := s.build(context.Background())
		if len(body) == 0 {
			return
		}
		s.mu.Lock()
		s.body = body
		s.fetchedAt = time.Now()
		s.mu.Unlock()
	}()
	return ch
}

func (s *Service) build(ctx context.Context) []byte {
	data, err := s.fetchReport(ctx)
	if err != nil {
		log.Printf("[qqmusic] report: %v", err)
		return nil
	}
	monthData, ok := data["monthData"].(map[string]any)
	if !ok || monthData == nil {
		log.Printf("[qqmusic] report has no monthData")
		return nil
	}

	data["updatedAt"] = time.Now().UnixMilli()
	s.enrichCovers(monthData)

	body, err := json.Marshal(data)
	if err != nil {
		log.Printf("[qqmusic] encode report: %v", err)
		return nil
	}
	return body
}

func (s *Service) fetchReport(ctx context.Context) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		s.reportURL,
		strings.NewReader(reportRequestBody),
	)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream status %d", res.StatusCode)
	}

	dec := json.NewDecoder(io.LimitReader(res.Body, maxReportSize))
	dec.UseNumber()
	var data map[string]any
	if err := dec.Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

// enrichCovers 并发查询封面。超过 coverBudget 未完成的请求继续在后台运行，
// 结果只写入封面缓存，下一次刷新时自然带上，不阻塞本次响应。
func (s *Service) enrichCovers(monthData map[string]any) {
	mids := collectSongMids(monthData)
	if len(mids) == 0 {
		return
	}

	collected := make(map[string]string, len(mids))
	pending := 0
	sem := make(chan struct{}, coverWorkers)
	results := make(chan coverResult, len(mids))

	for _, mid := range mids {
		cover, hasCover, cached := s.coverLookup(mid)
		if cached {
			if hasCover {
				collected[mid] = cover
			}
			continue
		}

		pending++
		go func(songMid string) {
			sem <- struct{}{}
			defer func() { <-sem }()
			cover := s.fetchCover(context.Background(), songMid)
			s.coverStore(songMid, cover)
			results <- coverResult{mid: songMid, cover: cover}
		}(mid)
	}

	timer := time.NewTimer(coverBudget)
	defer timer.Stop()
	for pending > 0 {
		select {
		case result := <-results:
			pending--
			if result.cover != "" {
				collected[result.mid] = result.cover
			}
		case <-timer.C:
			pending = 0
		}
	}

	applyCovers(monthData, collected)
}

type coverResult struct {
	mid   string
	cover string
}

func (s *Service) fetchCover(ctx context.Context, songMid string) string {
	payload, err := json.Marshal(map[string]any{
		"comm": map[string]any{"ct": 24},
		"req": map[string]any{
			"module": "music.pf_song_detail_svr",
			"method": "get_song_detail_yqq",
			"param":  map[string]any{"song_mid": songMid},
		},
	})
	if err != nil {
		return ""
	}

	ctx, cancel := context.WithTimeout(ctx, coverTimeout)
	defer cancel()

	endpoint := s.coverURL + "?format=json&data=" + url.QueryEscape(string(payload))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://y.qq.com/")

	res, err := s.client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return ""
	}

	dec := json.NewDecoder(io.LimitReader(res.Body, maxCoverSize))
	var payloadResp struct {
		Req struct {
			Data struct {
				TrackInfo struct {
					Album struct {
						Mid string `json:"mid"`
					} `json:"album"`
				} `json:"track_info"`
			} `json:"data"`
		} `json:"req"`
	}
	if err := dec.Decode(&payloadResp); err != nil {
		return ""
	}

	albumMid := payloadResp.Req.Data.TrackInfo.Album.Mid
	if albumMid == "" {
		return ""
	}
	return "https://y.gtimg.cn/music/photo_new/T002R300x300M000" + albumMid + ".jpg"
}

func (s *Service) coverLookup(mid string) (cover string, hasCover bool, cached bool) {
	s.coverMu.RLock()
	defer s.coverMu.RUnlock()
	entry, cached := s.covers[mid]
	return entry.url, entry.url != "", cached
}

func (s *Service) coverStore(mid, cover string) {
	s.coverMu.Lock()
	s.covers[mid] = coverEntry{url: cover}
	s.coverMu.Unlock()
}

func collectSongMids(monthData map[string]any) []string {
	seen := make(map[string]struct{})
	mids := make([]string, 0, 8)

	add := func(value any) {
		mid, ok := value.(string)
		if !ok || mid == "" {
			return
		}
		if _, exists := seen[mid]; exists {
			return
		}
		seen[mid] = struct{}{}
		mids = append(mids, mid)
	}

	for _, item := range asSlice(monthData["topSong"]) {
		song := asMap(item)
		if song == nil {
			continue
		}
		add(song["songMid"])
	}

	for _, item := range asSlice(monthData["topDataList"]) {
		entry := asMap(item)
		if entry == nil {
			continue
		}
		if repeat := asMap(entry["repeatSong"]); repeat != nil {
			add(repeat["songMid"])
		}
		if midnight := asMap(entry["midnightSong"]); midnight != nil {
			add(midnight["songMid"])
		}
		add(entry["favSongMid"])
	}

	return mids
}

func applyCovers(monthData map[string]any, covers map[string]string) {
	for _, item := range asSlice(monthData["topSong"]) {
		song := asMap(item)
		if song == nil {
			continue
		}
		mid, ok := song["songMid"].(string)
		if !ok {
			continue
		}
		if cover := covers[mid]; cover != "" {
			song["cover"] = cover
		}
	}

	for _, item := range asSlice(monthData["topDataList"]) {
		entry := asMap(item)
		if entry == nil {
			continue
		}

		if repeat := asMap(entry["repeatSong"]); repeat != nil {
			if mid, ok := repeat["songMid"].(string); ok {
				if cover := covers[mid]; cover != "" {
					repeat["cover"] = cover
				}
			}
		}
		if midnight := asMap(entry["midnightSong"]); midnight != nil {
			if mid, ok := midnight["songMid"].(string); ok {
				if cover := covers[mid]; cover != "" {
					midnight["cover"] = cover
				}
			}
		}
		if mid, ok := entry["favSongMid"].(string); ok {
			if cover := covers[mid]; cover != "" {
				entry["favSongCover"] = cover
			}
		}
	}
}

func asMap(value any) map[string]any {
	entry, _ := value.(map[string]any)
	return entry
}

func asSlice(value any) []any {
	items, _ := value.([]any)
	return items
}
