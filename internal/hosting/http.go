package hosting

import (
	"context"
	"errors"
	"github.com/max-panel/max-panel/internal/command"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"
)

func attachment(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Type", "application/octet-stream")
}
func (m *Manager) Overview() (any, error) {
	// Never report completion alongside a catalog read before the site was saved.
	job := m.Status()
	sites, err := m.sites()
	if err != nil {
		return nil, err
	}
	return map[string]any{"enabled": true, "sites": sites, "job": job, "modules": modules(), "php": phpVersions(), "node": nodeVersions(), "node_releases": nodeReleases(), "php_releases": phpReleases(), "panel_port": m.panel}, nil
}
func (m *Manager) Access(w http.ResponseWriter, r *http.Request) (any, error) {
	end, err := m.begin()
	if err != nil {
		return nil, err
	}
	defer end()
	q := r.URL.Query()
	s, err := m.site(q.Get("id"))
	if err != nil {
		return nil, err
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Minute))
	switch r.URL.Path {
	case "/api/hosting/files":
		return nil, m.files(w, r, s)
	case "/api/hosting/details":
		details := map[string]any{"site": s, "path": s.Root(), "backups": m.backups(s)}
		if s.TLS && q.Get("certificate") == "1" {
			details["certificate"] = inspectCertificate(r.Context(), s)
		}
		return details, nil
	case "/api/hosting/credentials":
		if !s.Database {
			return nil, errors.New("no database configured")
		}
		pw, e := m.readKey(s)
		if e != nil {
			return nil, e
		}
		return map[string]string{"user": s.ID, "database": s.ID, "password": string(pw), "host": "localhost"}, nil
	case "/api/hosting/archive":
		attachment(w, s.Domain+"-"+q.Get("backup")+".tar")
		return nil, m.download(s, q.Get("backup"), w)
	case "/api/hosting/import":
		if !s.Database || q.Get("confirm") != s.Domain {
			return nil, errors.New("choose a database and confirm the primary domain")
		}
		if r.ContentLength <= 0 || r.ContentLength > 64<<20 {
			return nil, errors.New("choose a plain SQL file up to 64 MiB")
		}
		f, e := os.CreateTemp(m.dir, ".sql-*")
		if e != nil {
			return nil, e
		}
		defer os.Remove(f.Name())
		defer f.Close()
		if n, e := io.Copy(f, http.MaxBytesReader(w, r.Body, 64<<20)); e != nil || n != r.ContentLength {
			return nil, errors.New("incomplete SQL upload")
		}
		if _, e = f.Seek(0, 0); e != nil {
			return nil, e
		}
		before, e := m.backup(s)
		if e != nil {
			return nil, e
		}
		if e = m.databaseStream(s, f, nil); e != nil {
			return nil, errors.Join(errors.New("import failed. Check the SQL format. A backup was saved before import"), m.restoreDB(s, before))
		}
		return map[string]bool{"ok": true}, nil
	case "/api/hosting/export":
		if !s.Database {
			return nil, errors.New("no database configured")
		}
		attachment(w, s.Domain+".sql")
		return nil, m.databaseStream(s, nil, w)
	case "/api/hosting/logs":
		result, e := logs(r.Context(), s, q.Get("type"))
		return map[string]string{"logs": result}, e
	}
	return nil, errors.New("unknown website request")
}
func logs(ctx context.Context, s Site, kind string) (string, error) {
	if kind == "application" && s.App() {
		return command.Run(ctx, 8*time.Second, "journalctl", "--no-pager", "-u", s.Unit(), "-n", "100")
	}
	if kind != "access" && kind != "error" {
		return "", errors.New("select a valid log")
	}
	return command.Run(ctx, 5*time.Second, "tail", "-n", strconv.Itoa(100), "/var/log/nginx/"+s.ID+"."+kind+".log")
}
