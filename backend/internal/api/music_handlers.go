package api

import "net/http"

// handleQQMusic 保持与原 /api/qq-music 相同的协议：
// 200 + 原始报告 JSON；未配置密钥或上游不可用时 502 + {"error":"qq-music unavailable"}。
func (s *Server) handleQQMusic(w http.ResponseWriter, r *http.Request) {
	body := s.qqMusic.Payload(r.Context())
	if len(body) == 0 {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"qq-music unavailable"}`))
		return
	}

	w.Header().Set("Cache-Control", "public, s-maxage=300, stale-while-revalidate=86400")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
