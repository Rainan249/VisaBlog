// Package codetime 代理 codetime.dev 的编程总时长徽章数据。
//
// 上游不返回 CORS 头，浏览器不能直连；前端只请求同源的 /api/codetime。
// 返回结构保持 { label, message, seconds }，seconds 解析不出时为 null。
package codetime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultUpstreamURL = "https://codetime.dev/v3/users/shield?uid=37245"
	upstreamTimeout    = 10 * time.Second
	cacheTTL           = 20 * time.Minute
	maxBodySize        = 1 << 20
)

var (
	hoursPattern   = regexp.MustCompile(`(?i)(\d+)\s*h(?:rs?|ours?)?`)
	minutesPattern = regexp.MustCompile(`(?i)(\d+)\s*m(?:ins?|inutes?)?`)
)

// Service 持有缓存的 JSON、上游客户端和并发刷新状态。
type Service struct {
	client      *http.Client
	upstreamURL string
	timeout     time.Duration
	cacheTTL    time.Duration

	mu        sync.RWMutex
	body      []byte
	fetchedAt time.Time

	refreshMu sync.Mutex
	refreshCh chan struct{}
}

type payload struct {
	Label   string `json:"label"`
	Message string `json:"message"`
	Seconds *int64 `json:"seconds"`
}

// New 使用默认上游地址、10 秒超时和 20 分钟缓存创建服务。
func New() *Service {
	return newService(
		&http.Client{Timeout: upstreamTimeout},
		defaultUpstreamURL,
		upstreamTimeout,
		cacheTTL,
	)
}

func newService(client *http.Client, upstreamURL string, timeout, ttl time.Duration) *Service {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &Service{
		client:      client,
		upstreamURL: upstreamURL,
		timeout:     timeout,
		cacheTTL:    ttl,
	}
}

// Payload 返回可直接写给浏览器的 JSON。
//
// 缓存新鲜时直接命中；有旧数据时先返回旧数据并在后台刷新；
// 从来没有成功过时才阻塞等一次上游。返回 nil 表示上游不可用。
func (s *Service) Payload(ctx context.Context) []byte {
	body, fetchedAt, ok := s.snapshot()
	if ok && time.Since(fetchedAt) < s.cacheTTL {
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
	result, err := s.fetch(ctx)
	if err != nil {
		log.Printf("[codetime] %v", err)
		return nil
	}
	body, err := json.Marshal(result)
	if err != nil {
		log.Printf("[codetime] encode: %v", err)
		return nil
	}
	return body
}

func (s *Service) fetch(ctx context.Context) (*payload, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.upstreamURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream status %d", res.StatusCode)
	}

	dec := json.NewDecoder(io.LimitReader(res.Body, maxBodySize))
	var data map[string]any
	if err := dec.Decode(&data); err != nil {
		return nil, err
	}

	message, _ := data["message"].(string)
	message = strings.TrimSpace(message)
	if message == "" {
		return nil, fmt.Errorf("upstream message is empty")
	}

	label, _ := data["label"].(string)
	if label == "" {
		label = "CodeTime"
	}

	return &payload{
		Label:   label,
		Message: message,
		Seconds: parseMessage(message),
	}, nil
}

// parseMessage 把 "30hrs 57mins" 解析成秒数；识别不出任何单位时返回 nil。
func parseMessage(message string) *int64 {
	hours, hasHours := firstNumber(hoursPattern, message)
	minutes, hasMinutes := firstNumber(minutesPattern, message)
	if !hasHours && !hasMinutes {
		return nil
	}
	seconds := hours*3600 + minutes*60
	return &seconds
}

// firstNumber 返回第一个后面不跟字母的数字。
// 不用 \b：在 "30hrs57mins" 里 hrs 后面紧跟数字，不构成词边界。
func firstNumber(pattern *regexp.Regexp, message string) (int64, bool) {
	for _, match := range pattern.FindAllStringSubmatchIndex(message, -1) {
		if match[1] < len(message) && isLetter(message[match[1]]) {
			continue
		}
		value, err := strconv.ParseInt(message[match[2]:match[3]], 10, 64)
		if err != nil {
			continue
		}
		return value, true
	}
	return 0, false
}

func isLetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
