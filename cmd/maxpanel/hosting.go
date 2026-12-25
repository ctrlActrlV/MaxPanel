package main

import (
	"github.com/max-panel/max-panel/internal/hosting"
	"github.com/max-panel/max-panel/internal/store"
	"net/http"
)

func (s *server) hostingRoutes(mux *http.ServeMux) {
	for _, pattern := range []string{"GET /api/hosting", "POST /api/hosting", "GET /api/hosting/details", "GET /api/hosting/files", "POST /api/hosting/files", "GET /api/hosting/archive", "GET /api/hosting/export", "POST /api/hosting/import", "GET /api/hosting/logs", "POST /api/hosting/credentials"} {
		mux.Handle(pattern, s.requireAuth(http.HandlerFunc(s.handleHosting)))
	}
}
func (s *server) handleHosting(w http.ResponseWriter, r *http.Request) {
	if s.hosting == nil {
		if r.URL.Path == "/api/hosting" && r.Method == "GET" {
			writeJSON(w, 200, map[string]bool{"enabled": false})
			return
		}
		writeError(w, 503, "hosting requires the installed service")
		return
	}
	sess, _ := s.currentSession(r)
	ip := clientIP(r)
	audit := func(action, target string, ok bool) {
		state := "ok"
		if !ok {
			state = "failed"
		}
		_ = s.store.AppendAudit(store.AuditEntry{Actor: sess.Username, IP: ip, Action: "hosting_" + short(action), Target: short(target), Status: state})
	}
	var data any
	var err error
	if r.URL.Path == "/api/hosting" {
		if r.Method == "POST" {
			var req hosting.Request
			if decodeJSON(r, &req) != nil {
				writeError(w, 400, "invalid website request")
				return
			}
			action := req.Action
			err = s.hosting.Start(req, func(id string, ok bool) { audit(action, id, ok) })
			if err != nil {
				writeError(w, 409, err.Error())
				return
			}
			writeJSON(w, 202, map[string]bool{"accepted": true})
			return
		}
		data, err = s.hosting.Overview()
	} else {
		data, err = s.hosting.Access(w, r)
		if r.Method == "POST" || r.URL.Path == "/api/hosting/archive" || r.URL.Path == "/api/hosting/export" {
			audit(r.URL.Path[len("/api/hosting/"):]+r.URL.Query().Get("action"), r.URL.Query().Get("id"), err == nil)
		}
	}
	if err != nil {
		w.Header().Del("Content-Disposition")
		writeError(w, 400, err.Error())
		return
	}
	if data != nil {
		writeJSON(w, 200, data)
	}
}
