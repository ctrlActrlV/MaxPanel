package hosting

import (
	"archive/zip"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func manager(t *testing.T) *Manager {
	m := &Manager{dir: t.TempDir(), panel: 8443, ssh: 2222}
	if e := os.Mkdir(m.dir+"/sites", 0700); e != nil {
		t.Fatal(e)
	}
	return m
}
func TestPlan(t *testing.T) {
	m := manager(t)
	for _, kind := range []string{"php", "static", "wordpress", "python", "node", "proxy"} {
		s, err := m.plan(Request{Domain: "Example.TEST.", Kind: kind, Aliases: []string{"www.example.test"}, Port: 8080, Admin: "test-owner", Password: "long-password", Email: "test@example.test"})
		if err != nil || s.Domain != "example.test" || !validID.MatchString(s.ID) {
			t.Fatalf("site %s: %v", kind, err)
		}
	}
	s, err := m.plan(Request{Kind: "static", Domain: "example.test", Aliases: []string{"www.example.test"}})
	if err != nil || m.save(s) != nil {
		t.Fatal("catalog failure")
	}
	for _, name := range []string{"www.example.test", "EXAMPLE.TEST", "http://bad.test", "bad host.tld", "*.example.test", "127.0.0.1", "bad..test", "bad.test;", "localhost"} {
		if _, err = m.plan(Request{Domain: name, Kind: "php"}); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, port := range []int{22, 2222, 3306, 8443, 65536} {
		if _, err = m.plan(Request{Kind: "proxy", Domain: "new.test", Port: port}); err == nil {
			t.Errorf("reserved port %d", port)
		}
	}
}
func TestConfiguration(t *testing.T) {
	m := manager(t)
	for _, arg := range []string{"../app.js", "server.js --foo", "bad.service", "-file.js", "/abs.js", "npm run anything"} {
		if _, err := entry("node", arg); err == nil {
			t.Errorf("invalid entry %q", arg)
		}
	}
	if _, err := entry("python", "app:main"); err != nil {
		t.Error(err)
	}
	s, _ := m.plan(Request{Kind: "php", Domain: "example.test"})
	s.Runtime = "8.2"
	next := s
	next.Runtime = "8.4"
	if next.socket() == s.socket() || !strings.Contains(pool(next), next.socket()) || !strings.Contains(nginx(next), next.socket()) {
		t.Fatal("PHP version switch must provision a distinct socket before retiring the previous pool")
	}
	if !strings.Contains(nginx(s), s.socket()) || !strings.Contains(pool(s), s.socket()) || !strings.Contains(pool(s), "pm = ondemand") {
		t.Fatal("PHP isolation")
	}
	s.TLS = true
	s.Paused = true
	if !strings.Contains(nginx(s), "return 503") || !strings.Contains(nginx(s), "/.well-known/acme-challenge/") {
		t.Fatal("pause and renewal")
	}
	s.Kind = "node"
	s.Port = 18000
	s.Entry = "server.js"
	if !strings.Contains(unit(s), "User="+s.ID) || !strings.Contains(unit(s), "PORT=18000") {
		t.Fatal("app isolation")
	}
}
func TestRollback(t *testing.T) {
	file := t.TempDir() + "/site.conf"
	if err := atomicWrite(file, []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	err := replace(file, "new", func() error {
		b, _ := os.ReadFile(file)
		if string(b) == "new" {
			return errors.New("validation failed")
		}
		return nil
	})
	b, _ := os.ReadFile(file)
	if err == nil || string(b) != "active" {
		t.Fatal("last working config must survive")
	}
}
func TestFiles(t *testing.T) {
	for _, name := range []string{"/etc", "../", "docs/../file", "a\\b", "../file", "a\nb", ""} {
		if safePath(name) {
			t.Errorf("accepted path %s", name)
		}
	}
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = put(root, "index.html", strings.NewReader("old"), 3, false); err != nil {
		t.Fatal(err)
	}
	if put(root, "index.html", strings.NewReader("new"), 3, false) == nil {
		t.Error("unexpected overwrite")
	}
	if put(root, "index.html", strings.NewReader("cut"), 9, true) == nil {
		t.Error("accepted partial upload")
	}
	data, _ := root.ReadFile("index.html")
	if string(data) != "old" {
		t.Error("partial upload changed live data")
	}
	if err = os.Symlink("/etc/hostname", dir+"/link"); err != nil {
		t.Fatal(err)
	}
	if _, err = regular(root, "link"); err == nil {
		t.Fatal("followed symlink")
	}
}

func TestAliasChallenge(t *testing.T) {
	old := Site{Domain: "example.test", Aliases: []string{"one.example.test", "two.example.test"}, TLS: true}
	next := old
	next.Aliases = []string{"one.example.test", "new.example.test"}
	block := aliasChallenge(old, next)
	if !strings.Contains(block, "server_name new.example.test;") || strings.Contains(block, "one.example.test") || strings.Contains(block, "two.example.test") || !strings.Contains(block, "return 404") || !strings.Contains(block, "root "+challenges+";") {
		t.Fatalf("unexpected challenge configuration: %s", block)
	}
	next.Aliases = nil
	if aliasChallenge(old, next) != "" {
		t.Fatal("removing aliases needs no temporary server")
	}
}

func TestSelectedPHPVersion(t *testing.T) {
	m := manager(t)
	for _, kind := range []string{"php", "wordpress"} {
		s, err := m.plan(Request{Kind: kind, Domain: "example.test", Runtime: "8.2",
			Admin: "owner", Email: "owner@example.test", Password: "example-password"})
		if err != nil || s.Runtime != "8.2" {
			t.Fatalf("%s ignored selected version: %q, %v", kind, s.Runtime, err)
		}
	}
}

func TestMaintenanceLock(t *testing.T) {
	m := manager(t)
	second := &Manager{dir: m.dir}
	end, err := m.begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.begin(); err == nil {
		t.Fatal("second manager acquired lock during write")
	}
	end()
	end, err = second.begin()
	if err != nil {
		t.Fatal(err)
	}
	end()
}

func TestStrictFileMethods(t *testing.T) {
	m := manager(t)
	for _, action := range []string{"upload", "remove", "mkdir", "extract"} {
		if fileMethod(action) != http.MethodPost {
			t.Fatalf("wrong verb for %s", action)
		}
		for _, method := range []string{"GET", "HEAD", "PUT", "DELETE"} {
			req := httptest.NewRequest(method, "/api/hosting/files?path=index.html&action="+action, nil)
			err := m.files(httptest.NewRecorder(), req, Site{})
			if err == nil || err.Error() != "invalid path or method" {
				t.Fatalf("unexpected request accepted for %s", action)
			}
		}
	}
	for _, action := range []string{"read", "list", "download"} {
		if fileMethod(action) != http.MethodGet {
			t.Fatalf("wrong method for %s", action)
		}
	}
}
func TestPrivateReplacementAndDuplicateZIP(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = root.WriteFile("config.php", []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = put(root, "config.php", strings.NewReader("new"), 3, true); err != nil {
		t.Fatal(err)
	}
	if info, err := root.Stat("config.php"); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private permissions changed")
	}
	f, err := root.Create("site.zip")
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for range 2 {
		out, e := z.Create("index.html")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = out.Write([]byte("fixture")); e != nil {
			t.Fatal(e)
		}
	}
	if z.Close() != nil || f.Close() != nil {
		t.Fatal("zip fixture")
	}
	if unpack(root, "site.zip", true) == nil || exists(dir+"/index.html") {
		t.Fatal("duplicate archive wrote files")
	}
}
func TestCatalogValidation(t *testing.T) {
	m := manager(t)
	base := Site{ID: "mp112233445566", Domain: "sample.test", Kind: "static"}
	for _, update := range []func(*Site){
		func(s *Site) { s.Domain = "invalid domain" },
		func(s *Site) { s.Aliases = []string{s.Domain} },
		func(s *Site) { s.Kind = "proxy"; s.Port = m.panel },
		func(s *Site) { s.Kind = "php"; s.Runtime = "unknown" },
		func(s *Site) { s.Kind = "node"; s.Port = 18001; s.Entry = "server.js"; s.Runtime = "invalid" },
		func(s *Site) { s.Kind = "python"; s.Port = 18002; s.Entry = "bad"; s.Runtime = "python3" },
	} {
		s := base
		update(&s)
		if m.save(s) == nil {
			t.Fatal("stored malformed catalog entry")
		}
	}
	if err := os.WriteFile(m.path(base.ID), []byte(`{"id":"mp112233445566","domain":"sample.test","kind":"proxy","port":8443}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.sites(); err == nil {
		t.Fatal("loaded invalid catalog")
	}
	if err := os.Mkdir(m.dir+"/keys", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.key(base.ID), []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.readKey(base); err == nil {
		t.Fatal("accepted malformed key")
	}
}

func TestJobField(t *testing.T) {
	m := manager(t)
	if err := m.save(Site{ID: "mp000000000001", Domain: "other.example", Kind: "static"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		domain  string
		aliases []string
		field   string
		index   int
	}{
		{"single", nil, "domain", -1},
		{"shop.example.com", []string{"mxpanel"}, "aliases", 0},
		{"shop.example.com", []string{"ok.example.com", "OTHER.example"}, "aliases", 1},
		{"shop.example.com", []string{"shop.example.com."}, "aliases", 0},
		{"shop.example.com", []string{"https://private:secret@shop.example.com"}, "aliases", 0},
	} {
		_, err := m.plan(Request{Kind: "php", Domain: tc.domain, Aliases: tc.aliases})
		if err == nil {
			t.Fatal("expected invalid address")
		}
		var j Job
		j.fail(errors.Join(err))
		if j.Error != err.Error() || strings.Contains(j.Error, "secret") || j.Field != tc.field ||
			(tc.index < 0 && j.Index != nil) || (tc.index >= 0 && (j.Index == nil || *j.Index != tc.index)) {
			t.Fatalf("unexpected job: %+v", j)
		}
	}
}
