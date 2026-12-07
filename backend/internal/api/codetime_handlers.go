package api

import "net/http"

// handleCodeTime 保持与原 /api/codetime 相同的协议：
// 200 + {label,message,seconds}；上游不可用时 502 + {"error":"codetime unavailable"}。
func (s *Server) handleCodeTime(w http.ResponseWriter, r *http.Request) {
	body := s.codeTime.Payload(r.Context())
	if len(body) == 0 {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"codetime unavailable"}`))
		return
	}

	w.Header().Set("Cache-Control", "public, s-maxage=600, stale-while-revalidate=86400")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
