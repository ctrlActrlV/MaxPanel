// Package hosting manages a single server's websites. Only the installed
// service opts in to provisioning. Its catalog is kept outside site directories.
package hosting

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	homes      = "/srv/maxpanel"
	challenges = "/var/lib/maxpanel-acme"
	units      = "/etc/systemd/system/"
	conf       = "/etc/nginx/conf.d/"
)

var (
	validID    = regexp.MustCompile(`^mp[a-f0-9]{12}$`)
	label      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	phpVersion = regexp.MustCompile(`^8\.[0-9]{1,2}$`)
	nodeMajor  = regexp.MustCompile(`^[1-9][0-9]{1,2}$`)
	nodeEntry  = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_/-]*\.(cjs|mjs|js)$`)
	pyEntry    = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*(\.[a-zA-Z_][a-zA-Z_0-9]*)*:[a-zA-Z_][a-zA-Z_0-9]*$`)
	backupID   = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[a-f0-9]{6}$`)
)

type Site struct {
	ID       string    `json:"id"`
	Domain   string    `json:"domain"`
	Aliases  []string  `json:"aliases"`
	Kind     string    `json:"kind"`
	Runtime  string    `json:"runtime,omitempty"`
	Entry    string    `json:"entry,omitempty"`
	Port     int       `json:"port,omitempty"`
	Email    string    `json:"email,omitempty"`
	Database bool      `json:"database"`
	TLS      bool      `json:"tls"`
	Paused   bool      `json:"paused"`
	Created  time.Time `json:"created"`
}
type Request struct {
	Action   string   `json:"action"`
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Domain   string   `json:"domain"`
	Aliases  []string `json:"aliases"`
	Runtime  string   `json:"runtime"`
	Entry    string   `json:"entry"`
	Port     int      `json:"port"`
	Email    string   `json:"email"`
	Database bool     `json:"database"`
	TLS      bool     `json:"tls"`
	Title    string   `json:"title"`
	Admin    string   `json:"admin"`
	Password string   `json:"password"`
	Backup   string   `json:"backup"`
	Confirm  string   `json:"confirm"`
	Module   string   `json:"module"`
}

// Keep Error compatible with older clients. Index is zero-based in the submitted aliases.
type fieldError struct {
	error
	field string
	index *int
}

func invalid(field string, err error) error { return &fieldError{error: err, field: field} }

func invalidName(position int, err error) error {
	if position == 0 {
		return invalid("domain", err)
	}
	i := position - 1
	return &fieldError{error: err, field: "aliases", index: &i}
}

type Job struct {
	Operation string `json:"operation,omitempty"`
	Field     string `json:"field,omitempty"`
	Index     *int   `json:"index,omitempty"`
	Action    string `json:"action"`
	Running   bool   `json:"running"`
	Step      string `json:"step"`
	Error     string `json:"error,omitempty"`
	ID        string `json:"id,omitempty"`
}
type Manager struct {
	dir        string
	panel, ssh int
	gate       sync.Mutex
	mu         sync.Mutex
	job        Job
}

func New(dir string, panel, ssh int) (*Manager, error) {
	if os.Geteuid() != 0 {
		return nil, errors.New("hosting requires the installed system service")
	}
	m := &Manager{dir: filepath.Join(dir, "hosting"), panel: panel, ssh: ssh}
	for _, d := range []string{m.dir, m.dir + "/sites", m.dir + "/backups", m.dir + "/keys"} {
		if err := os.MkdirAll(d, 0700); err != nil {
			return nil, err
		}
	}
	if _, err := m.sites(); err != nil {
		return nil, err
	}
	return m, nil
}
func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
func (s Site) Home() string { return homes + "/" + s.ID }
func (s Site) App() bool    { return s.Kind == "node" || s.Kind == "python" }
func (s Site) PHP() bool    { return s.Kind == "php" || s.Kind == "wordpress" }
func (s Site) Root() string {
	if s.App() {
		return s.Home() + "/app"
	}
	return s.Home() + "/public"
}
func (s Site) names() []string           { return append([]string{s.Domain}, s.Aliases...) }
func (s Site) Unit() string              { return "maxpanel-" + s.ID + ".service" }
func (s Site) vhost() string             { return conf + "maxpanel-" + s.ID + ".conf" }
func (s Site) pool() string              { return "/etc/php/" + s.Runtime + "/fpm/pool.d/" + s.ID + ".conf" }
func (m *Manager) path(id string) string { return m.dir + "/sites/" + id + ".json" }
func (m *Manager) key(id string) string  { return m.dir + "/keys/" + id }
func (m *Manager) site(id string) (Site, error) {
	var s Site
	if !validID.MatchString(id) {
		return s, errors.New("choose a valid site")
	}
	raw, err := os.ReadFile(m.path(id))
	if err != nil {
		return s, errors.New("site not found")
	}
	if err = json.Unmarshal(raw, &s); err != nil || s.ID != id || !m.validRecord(s) {
		return Site{}, errors.New("invalid site record")
	}
	return s, nil
}

// Records restored from disk must meet the same structural constraints as new
// sites before their values can reach Nginx, systemd, or filesystem paths.
func (m *Manager) validRecord(s Site) bool {
	if !validID.MatchString(s.ID) || len(s.Aliases) > 15 || (s.TLS && !validEmail(s.Email)) {
		return false
	}
	seen := map[string]bool{}
	for _, name := range s.names() {
		if normalized, err := domain(name); err != nil || name != normalized || seen[name] {
			return false
		}
		seen[name] = true
	}
	if s.App() {
		first, err := entry(s.Kind, s.Entry)
		if err != nil || first != s.Entry || s.Port < 18000 || s.Port >= 20000 || !m.allowedPort(s.Port) {
			return false
		}
		if s.Kind == "python" {
			return s.Runtime == "python3"
		}
		return s.Runtime == "system" || nodeMajor.MatchString(s.Runtime)
	}
	if s.Entry != "" {
		return false
	}
	if s.Kind == "proxy" {
		return s.Runtime == "" && m.allowedPort(s.Port)
	}
	if s.Port != 0 {
		return false
	}
	if s.PHP() {
		return phpVersion.MatchString(s.Runtime) && (s.Kind != "wordpress" || s.Database)
	}
	return s.Kind == "static" && s.Runtime == ""
}

func (m *Manager) allowedPort(port int) bool {
	return port >= 1024 && port <= 65535 && port != m.panel && port != m.ssh && !slices.Contains([]int{2375, 2376, 3306, 5432, 6379, 11211}, port)
}

func (m *Manager) sites() ([]Site, error) {
	files, e := os.ReadDir(m.dir + "/sites")
	if e != nil {
		return nil, e
	}
	list := []Site{}
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".json") {
			s, err := m.site(strings.TrimSuffix(f.Name(), ".json"))
			if err != nil {
				return nil, err
			}
			list = append(list, s)
		}
	}
	slices.SortFunc(list, func(a, b Site) int { return strings.Compare(a.Domain, b.Domain) })
	return list, nil
}
func atomicWrite(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".mp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func (m *Manager) save(s Site) error {
	if !m.validRecord(s) {
		return errors.New("invalid site record")
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return atomicWrite(m.path(s.ID), raw, 0600)
}
func domain(raw string) (string, error) {
	n := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	parts := strings.Split(n, ".")
	if len(n) > 253 || len(parts) < 2 || net.ParseIP(n) != nil || len(parts[len(parts)-1]) < 2 {
		return "", errors.New("enter a complete domain without a scheme or port")
	}
	for _, p := range parts {
		if !label.MatchString(p) {
			return "", errors.New("invalid domain label. Use ASCII or punycode")
		}
	}
	if _, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
		return "", errors.New("domain suffix must contain letters")
	}
	return n, nil
}
func (m *Manager) names(s *Site, primary string, aliases []string) error {
	if len(aliases) > 15 {
		return invalidName(16, errors.New("use at most 15 aliases"))
	}
	sites, err := m.sites()
	if err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, site := range sites {
		if site.ID != s.ID {
			for _, v := range site.names() {
				taken[v] = true
			}
		}
	}
	s.Aliases = []string{}
	for i, raw := range append([]string{primary}, aliases...) {
		n, e := domain(raw)
		if e != nil {
			return invalidName(i, e)
		}
		if taken[n] {
			return invalidName(i, fmt.Errorf("%s already belongs to a site or appears twice", n))
		}
		taken[n] = true
		if i == 0 {
			s.Domain = n
		} else {
			s.Aliases = append(s.Aliases, n)
		}
	}
	return nil
}
func validEmail(email string) bool {
	a, e := mail.ParseAddress(email)
	return e == nil && a.Address == email && !strings.HasPrefix(email, "-") && len(email) <= 254
}
func entry(kind, raw string) (string, error) {
	if kind == "node" {
		if raw == "" {
			raw = "server.js"
		}
		if raw == "npm start" || nodeEntry.MatchString(raw) {
			return raw, nil
		}
	} else if kind == "python" {
		if raw == "" {
			raw = "app:application"
		}
		if pyEntry.MatchString(raw) {
			return raw, nil
		}
	}
	return "", errors.New("choose a Node entry file, npm start, or a Python module:callable")
}
func (m *Manager) plan(req Request) (Site, error) {
	s := Site{ID: "mp" + random(6), Kind: req.Kind, Email: req.Email, Created: time.Now().UTC()}
	if err := m.names(&s, req.Domain, req.Aliases); err != nil {
		return s, err
	}
	if (req.TLS || s.Kind == "wordpress") && !validEmail(req.Email) {
		return s, invalid("email", errors.New("provide a valid email address"))
	}
	switch s.Kind {
	case "static":
	case "php", "wordpress":
		if req.Runtime != "" && !phpVersion.MatchString(req.Runtime) {
			return s, invalid("runtime", errors.New("select a supported PHP version"))
		}
		s.Runtime = req.Runtime
		if s.Kind == "wordpress" {
			field := ""
			switch {
			case !regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,48}$`).MatchString(req.Admin):
				field = "admin"
			case len(req.Password) < 12 || len(req.Password) > 256:
				field = "password"
			case len(req.Title) > 150:
				return s, invalid("title", errors.New("use a title of at most 150 bytes"))
			}
			if field != "" {
				return s, invalid(field, errors.New("WordPress needs a valid administrator name and a password of 12 to 256 bytes"))
			}
		}
	case "node", "python":
		first, err := entry(s.Kind, req.Entry)
		if err != nil {
			return s, invalid("entry", err)
		}
		s.Entry = first
		if s.Kind == "node" && !validNode(req.Runtime) {
			return s, invalid("runtime", errors.New("select an available Node.js version"))
		}
		s.Runtime = req.Runtime
	case "proxy":
		if !m.allowedPort(req.Port) {
			return s, invalid("port", errors.New("choose an application port from 1024 to 65535 outside management and database ports"))
		}
		sites, err := m.sites()
		if err != nil {
			return s, err
		}
		for _, other := range sites {
			if other.App() && other.Port == req.Port {
				return s, invalid("port", errors.New("this port belongs to another website"))
			}
		}
		s.Port = req.Port
	default:
		return s, errors.New("choose a website type")
	}
	return s, nil
}
func (m *Manager) step(value string) { m.mu.Lock(); defer m.mu.Unlock(); m.job.Step = value }
func (m *Manager) Status() Job       { m.mu.Lock(); defer m.mu.Unlock(); return m.job }

// The installer and recovery CLI take the same advisory lock. Keep it for
// the whole job, including the backup and rollback paths.
func (m *Manager) begin() (func(), error) {
	if !m.gate.TryLock() {
		return nil, errors.New("a website operation is in progress. Try again shortly")
	}
	f, err := os.OpenFile(m.dir+"/operation.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		m.gate.Unlock()
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		m.gate.Unlock()
		return nil, errors.New("website maintenance is in progress. Try again shortly")
	}
	return func() { f.Close(); m.gate.Unlock() }, nil
}

func (m *Manager) Start(req Request, done func(string, bool)) error {
	if !slices.Contains([]string{"create", "install", "repair", "pause", "resume", "restart", "runtime", "dependencies", "domains", "ssl", "database", "rotate", "drop", "backup", "restore", "remove-backup", "delete"}, req.Action) {
		return errors.New("unknown action")
	}
	end, err := m.begin()
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.job = Job{Operation: random(8), Running: true, Action: req.Action, Step: "Preparing changes"}
	m.mu.Unlock()
	go func() {
		defer end()
		id, err := m.execute(req)
		done(id, err == nil)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.job.Running = false
		m.job.ID = id
		if err != nil {
			m.job.fail(err)
		} else {
			m.job.Step = "Completed"
		}
	}()
	return nil
}

func (j *Job) fail(err error) {
	j.Error = err.Error()
	var issue *fieldError
	if errors.As(err, &issue) {
		j.Field, j.Index = issue.field, issue.index
	}
}
