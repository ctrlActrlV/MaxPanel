package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/max-panel/max-panel/internal/auth"
	"github.com/max-panel/max-panel/internal/firewall"
	"github.com/max-panel/max-panel/internal/hosting"
	"github.com/max-panel/max-panel/internal/metrics"
	"github.com/max-panel/max-panel/internal/services"
	"github.com/max-panel/max-panel/internal/store"
	"github.com/max-panel/max-panel/internal/web"
)

var Version = "v0.4.0"

func sessionCookieName(r *http.Request) string {
	if r.TLS != nil {
		return "__Host-maxpanel_session"
	}
	return "maxpanel_session"
}

type server struct {
	hosting   *hosting.Manager
	store     *store.Store
	sessions  *auth.SessionManager
	limiter   *auth.RateLimiter
	collector *metrics.Collector
	adminMu   sync.Mutex
	actionMu  sync.Mutex
	pending   enrollment
	panelPort int
	sshPort   int
}

type enrollment struct {
	secret, session string
	expires         time.Time
}

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{2,31}$`)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--site-file" {
		if err := hosting.FileWorker(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	enableHosting := flag.Bool("hosting", false, "Enable managed websites on this host")
	listenAddr := flag.String("listen", "127.0.0.1:8080", "Address to listen on (e.g. 0.0.0.0:8443 or 127.0.0.1:8080)")
	dataDir := flag.String("data-dir", "/var/lib/maxpanel", "Directory for MAX Panel state")
	tlsCert := flag.String("tls-cert", "", "Path to TLS certificate PEM file (enables HTTPS)")
	tlsKey := flag.String("tls-key", "", "Path to TLS private key PEM file (enables HTTPS)")
	resetPassword := flag.Bool("reset-password-stdin", false, "Set admin password from one line on stdin with the service stopped")
	resetTOTP := flag.Bool("reset-totp", false, "Remove the authenticator with the service stopped")
	token := flag.Bool("setup-token", false, "Print the unused setup token and exit")
	makeTLS := flag.String("init-tls", "", "Create a local certificate in this directory, or show its fingerprint")
	check := flag.Bool("check", false, "Verify the running panel with the configured certificate")
	sshPort := flag.Int("ssh-port", 22, "SSH port protected in firewall controls")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("MAX Panel %s\n", Version)
		return
	}

	if *token {
		value, err := store.ReadToken(*dataDir)
		if err != nil {
			log.Fatal(err)
		}
		if value != "" {
			fmt.Println(value)
		}
		return
	}
	host, port, err := net.SplitHostPort(*listenAddr)
	number, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || number < 1 || number > 65535 || net.ParseIP(host) == nil || *sshPort < 1 || *sshPort > 65535 {
		log.Fatal("use a numeric IP and a valid port")
	}
	if *makeTLS != "" {
		if err := prepareTLS(*makeTLS, net.ParseIP(host)); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *check {
		if err := healthCheck(host, port, *tlsCert); err != nil {
			log.Fatal(err)
		}
		return
	}
	if (*tlsCert == "") != (*tlsKey == "") || (*tlsCert == "" && !net.ParseIP(host).IsLoopback()) {
		log.Fatal("use both TLS files for network access")
	}
	if err := store.EnsurePrivate(*dataDir); err != nil {
		log.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(*dataDir, ".lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		log.Fatal("state in use, stop the service first")
	}
	st, err := store.Open(*dataDir)
	if err != nil {
		log.Fatalf("failed to open state store in %s: %v", *dataDir, err)
	}

	if *resetPassword || *resetTOTP {
		admin := st.GetAdmin()
		if admin == nil {
			log.Fatal("complete setup first")
		}
		action := "cli_reset_totp"
		if *resetPassword {
			input := bufio.NewScanner(io.LimitReader(os.Stdin, 1026))
			if !input.Scan() {
				log.Fatal("password required")
			}
			hash, err := auth.HashPassword(input.Text())
			if err != nil {
				log.Fatal(err)
			}
			admin.PasswordHash = hash
			action = "cli_reset_password"
		} else {
			admin.TOTPSecret = ""
			admin.TOTPEnabled = false
			admin.LastTOTPStep = 0
		}
		if err := st.SaveAdmin(*admin); err != nil {
			log.Fatal(err)
		}
		_ = st.AppendAudit(store.AuditEntry{Actor: "local", Action: action, Status: "ok"})
		fmt.Println("Administrator updated.")
		return
	}
	srv := &server{
		panelPort: number, sshPort: *sshPort,
		store:     st,
		sessions:  auth.NewSessionManager(),
		limiter:   auth.NewRateLimiter(10, 5*time.Minute),
		collector: metrics.NewCollector(),
	}

	if *enableHosting {
		srv.hosting, err = hosting.New(*dataDir, number, *sshPort)
		if err != nil {
			log.Fatal(err)
		}
	}
	go srv.collector.Run()
	httpSrv := &http.Server{
		Addr:              *listenAddr,
		Handler:           srv.routes(),
		MaxHeaderBytes:    16 << 10,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	useTLS := *tlsCert != "" && *tlsKey != ""
	go func() {
		if useTLS {
			log.Printf("MAX Panel %s listening on https://%s (data: %s)", Version, *listenAddr, *dataDir)
			if err := httpSrv.ListenAndServeTLS(*tlsCert, *tlsKey); err != nil && err != http.ErrServerClosed {
				log.Fatalf("server error: %v", err)
			}
		} else {
			log.Printf("MAX Panel %s listening on http://%s (data: %s)", Version, *listenAddr, *dataDir)
			if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("server error: %v", err)
			}
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}

func (srv *server) routes() http.Handler {
	mux := http.NewServeMux()
	srv.hostingRoutes(mux)

	// Public API routes
	mux.HandleFunc("GET /api/status", srv.handleStatus)
	mux.HandleFunc("POST /api/setup", srv.handleSetup)
	mux.HandleFunc("POST /api/login", srv.handleLogin)
	mux.HandleFunc("POST /api/logout", srv.handleLogout)

	// Authenticated API routes
	mux.Handle("GET /api/processes", srv.requireAuth(http.HandlerFunc(srv.handleProcesses)))
	mux.Handle("GET /api/metrics", srv.requireAuth(http.HandlerFunc(srv.handleMetrics)))
	mux.Handle("GET /api/services", srv.requireAuth(http.HandlerFunc(srv.handleListServices)))
	mux.Handle("POST /api/services/action", srv.requireAuth(http.HandlerFunc(srv.handleServiceAction)))
	mux.Handle("GET /api/services/logs", srv.requireAuth(http.HandlerFunc(srv.handleServiceLogs)))
	mux.Handle("GET /api/firewall", srv.requireAuth(http.HandlerFunc(srv.handleFirewallStatus)))
	mux.Handle("POST /api/firewall/rule", srv.requireAuth(http.HandlerFunc(srv.handleFirewallAdd)))
	mux.Handle("DELETE /api/firewall/rule", srv.requireAuth(http.HandlerFunc(srv.handleFirewallDelete)))
	mux.Handle("POST /api/firewall/toggle", srv.requireAuth(http.HandlerFunc(srv.handleFirewallToggle)))
	mux.Handle("GET /api/audit", srv.requireAuth(http.HandlerFunc(srv.handleAudit)))
	mux.Handle("POST /api/security/password", srv.requireAuth(http.HandlerFunc(srv.handleChangePassword)))
	mux.Handle("POST /api/security/totp/init", srv.requireAuth(http.HandlerFunc(srv.handleTOTPInit)))
	mux.Handle("POST /api/security/totp/enable", srv.requireAuth(http.HandlerFunc(srv.handleTOTPEnable)))
	mux.Handle("POST /api/security/totp/disable", srv.requireAuth(http.HandlerFunc(srv.handleTOTPDisable)))

	// Embedded Web UI
	mux.Handle("/", web.Handler())

	guard := http.NewCrossOriginProtection()
	return securityHeaders(guard.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("X-Requested-With") != "maxpanel" {
				writeError(w, 403, "missing required request header")
				return
			}
			if strings.HasPrefix(r.URL.Path, "/api/security/") || r.URL.Path == "/api/setup" || r.URL.Path == "/api/login" {
				if !srv.adminMu.TryLock() {
					writeError(w, 429, "Another account request is in progress. Try again.")
					return
				}
				defer srv.adminMu.Unlock()
			} else if strings.HasPrefix(r.URL.Path, "/api/firewall/") || r.URL.Path == "/api/services/action" {
				if !srv.actionMu.TryLock() {
					writeError(w, 409, "Another server change is in progress. Try again.")
					return
				}
				defer srv.actionMu.Unlock()
			}
		}
		mux.ServeHTTP(w, r)
	})))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("unexpected trailing data")
	}
	return nil
}

func (s *server) currentSession(r *http.Request) (auth.Session, bool) {
	c, err := r.Cookie(sessionCookieName(r))
	if err != nil {
		return auth.Session{}, false
	}
	return s.sessions.Validate(c.Value)
}

func (s *server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.currentSession(r); !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/security/") && !s.limiter.Allow("account:"+clientIP(r)) {
			writeError(w, 429, "Too many account requests. Try again in five minutes.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) setSessionCookie(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	secure := r.TLS != nil
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(r),
		Value:    sess.Token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secure,
		Expires:  sess.ExpiresAt,
	})
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	admin := s.store.GetAdmin()
	sess, authed := s.currentSession(r)
	resp := map[string]any{
		"version":       Version,
		"needs_setup":   admin == nil,
		"authenticated": authed,
	}
	if admin != nil && authed {
		resp["totp_enabled"] = admin.TOTPEnabled
	}
	if authed {
		resp["username"] = sess.Username
		resp["hosting"] = s.hosting != nil
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if s.store.HasAdmin() {
		writeError(w, http.StatusConflict, "admin account already configured")
		return
	}
	var req struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !s.limiter.Allow(clientIP(r)) {
		writeError(w, 429, "Too many attempts. Try again in five minutes.")
		return
	}
	if !s.store.CanSetup(strings.TrimSpace(req.Token)) {
		writeError(w, 403, "Check the setup token on your server.")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !usernamePattern.MatchString(req.Username) {
		writeError(w, http.StatusBadRequest, "Use 3 to 32 letters, numbers, underscores, dots or hyphens. Start with a letter, number or underscore.")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateAdmin(strings.TrimSpace(req.Token), store.AdminUser{
		Username:     req.Username,
		PasswordHash: hash,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save admin user")
		return
	}
	s.limiter.Reset(clientIP(r))
	sess, err := s.sessions.Create(req.Username)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  req.Username,
		IP:     clientIP(r),
		Action: "setup_admin",
		Status: "ok",
	})
	s.setSessionCookie(w, r, sess)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "username": req.Username})
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limiter.Allow(ip) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts; try again in 5 minutes")
		return
	}
	admin := s.store.GetAdmin()
	if admin == nil {
		writeError(w, http.StatusBadRequest, "panel setup not completed")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !auth.VerifyPassword(req.Password, admin.PasswordHash) || req.Username != admin.Username {
		_ = s.store.AppendAudit(store.AuditEntry{
			Actor:  "unknown",
			IP:     ip,
			Action: "login",
			Status: "failed_credentials",
		})
		writeError(w, http.StatusUnauthorized, "Check your sign-in details. If you use an authenticator, enter a fresh code.")
		return
	}
	if admin.TOTPEnabled {
		step, valid := auth.TOTPStep(admin.TOTPSecret, req.TOTPCode, time.Now())
		if valid {
			var err error
			valid, err = s.store.ConsumeTOTP(*admin, step)
			if err != nil {
				writeError(w, 500, "Unable to save sign-in. Check panel storage.")
				return
			}
		}
		if !valid {
			_ = s.store.AppendAudit(store.AuditEntry{
				Actor:  req.Username,
				IP:     ip,
				Action: "login",
				Status: "failed_totp",
			})
			writeError(w, http.StatusUnauthorized, "Check your sign-in details. If you use an authenticator, enter a fresh code.")
			return
		}
	}
	s.limiter.Reset(ip)
	sess, err := s.sessions.Create(admin.Username)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  admin.Username,
		IP:     ip,
		Action: "login",
		Status: "ok",
	})
	s.setSessionCookie(w, r, sess)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "username": admin.Username})
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName(r)); err == nil {
		s.sessions.Revoke(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(r),
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1, Secure: r.TLS != nil,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.collector.Current())
}

func (s *server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	list, err := metrics.Processes("/proc")
	if err != nil {
		writeError(w, 500, "Unable to read process memory.")
		return
	}
	writeJSON(w, 200, map[string]any{"processes": list})
}

func (s *server) handleListServices(w http.ResponseWriter, r *http.Request) {
	list, err := services.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": list})
}

func (s *server) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.currentSession(r)
	var req struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	err := services.Action(r.Context(), req.Name, req.Action)
	status := "ok"
	if err != nil {
		status = "error"
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  sess.Username,
		IP:     clientIP(r),
		Action: "service_" + short(req.Action),
		Target: short(req.Name),
		Status: status,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleServiceLogs(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	out, err := services.Logs(r.Context(), name, lines)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": out})
}

func (s *server) handleFirewallStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, firewall.GetStatus(r.Context(), s.panelPort, s.sshPort))
}

func (s *server) handleFirewallAdd(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.currentSession(r)
	var req struct {
		Action string `json:"action"`
		Port   int    `json:"port"`
		Proto  string `json:"proto"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	err := firewall.AddRule(r.Context(), req.Action, req.Port, req.Proto, s.panelPort, s.sshPort)
	status := "ok"
	if err != nil {
		status = "error"
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  sess.Username,
		IP:     clientIP(r),
		Action: "ufw_" + short(req.Action),
		Target: fmt.Sprintf("%d/%s", req.Port, short(req.Proto)),
		Status: status,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleFirewallDelete(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.currentSession(r)
	num, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid rule number")
		return
	}
	err = firewall.DeleteRule(r.Context(), num, r.URL.Query().Get("rule"), s.panelPort, s.sshPort)
	status := "ok"
	if err != nil {
		status = "error"
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  sess.Username,
		IP:     clientIP(r),
		Action: "ufw_delete",
		Target: strconv.Itoa(num),
		Status: status,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleFirewallToggle(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.currentSession(r)
	var req struct {
		Enable *bool `json:"enable"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Enable == nil {
		writeError(w, 400, "Choose a firewall state.")
		return
	}
	// Allow for the rule preflight and the slower firewall activation.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(firewall.ToggleTimeout + 15*time.Second))
	err := firewall.SetEnabled(r.Context(), *req.Enable, s.panelPort, s.sshPort)
	action := "ufw_disable"
	if *req.Enable {
		action = "ufw_enable"
	}
	status := "ok"
	if err != nil {
		status = "error"
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  sess.Username,
		IP:     clientIP(r),
		Action: action,
		Status: status,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleAudit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"entries": s.store.ListAudit(50)})
}

func short(value string) string {
	if len(value) > 128 {
		return "invalid"
	}
	return value
}

func (s *server) credentialsChanged(w http.ResponseWriter, r *http.Request) {
	s.pending = enrollment{}
	s.sessions.RevokeAll()
	s.handleLogout(w, r)
}

func (s *server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.currentSession(r)
	admin := s.store.GetAdmin()
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !auth.VerifyPassword(req.CurrentPassword, admin.PasswordHash) {
		writeError(w, http.StatusForbidden, "current password is incorrect")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	admin.PasswordHash = hash
	if err := s.store.SaveAdmin(*admin); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update password")
		return
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  sess.Username,
		IP:     clientIP(r),
		Action: "password_change",
		Status: "ok",
	})
	s.credentialsChanged(w, r)
}

func (s *server) handleTOTPInit(w http.ResponseWriter, r *http.Request) {
	admin := s.store.GetAdmin()
	if admin.TOTPEnabled {
		writeError(w, 409, "Two-factor authentication is already enabled.")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if decodeJSON(r, &req) != nil || !auth.VerifyPassword(req.Password, admin.PasswordHash) {
		writeError(w, 403, "Check your current password.")
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate secret")
		return
	}
	session, _ := s.currentSession(r)
	s.pending = enrollment{secret, session.Token, time.Now().Add(10 * time.Minute)}
	writeJSON(w, http.StatusOK, map[string]string{
		"secret": secret,
		"uri":    auth.BuildOTPAuthURI("MAX Panel", admin.Username, secret),
	})
}

func (s *server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.currentSession(r)
	admin := s.store.GetAdmin()
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	step, valid := auth.TOTPStep(s.pending.secret, req.Code, time.Now())
	if admin.TOTPEnabled || s.pending.session != sess.Token || time.Now().After(s.pending.expires) || !valid {
		writeError(w, http.StatusBadRequest, "invalid verification code")
		return
	}
	admin.TOTPSecret = s.pending.secret
	admin.TOTPEnabled = true
	admin.LastTOTPStep = step
	if err := s.store.SaveAdmin(*admin); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to enable 2FA")
		return
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  sess.Username,
		IP:     clientIP(r),
		Action: "totp_enable",
		Status: "ok",
	})
	s.credentialsChanged(w, r)
}

func (s *server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.currentSession(r)
	admin := s.store.GetAdmin()
	var req struct {
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	step, valid := auth.TOTPStep(admin.TOTPSecret, req.Code, time.Now())
	if !admin.TOTPEnabled || !auth.VerifyPassword(req.Password, admin.PasswordHash) || !valid || step <= admin.LastTOTPStep {
		writeError(w, http.StatusForbidden, "Check your password and enter a fresh authenticator code.")
		return
	}
	admin.TOTPEnabled = false
	admin.LastTOTPStep = 0
	admin.TOTPSecret = ""
	if err := s.store.SaveAdmin(*admin); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to disable 2FA")
		return
	}
	_ = s.store.AppendAudit(store.AuditEntry{
		Actor:  sess.Username,
		IP:     clientIP(r),
		Action: "totp_disable",
		Status: "ok",
	})
	s.credentialsChanged(w, r)
}
