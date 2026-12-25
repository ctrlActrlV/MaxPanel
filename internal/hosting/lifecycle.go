package hosting

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"
)

func makeHome(s Site) error {
	if err := os.Mkdir(s.Home(), 0711); err != nil {
		return err
	}
	if err := os.Chmod(s.Home(), 0711); err != nil {
		return err
	}
	if err := run(nil, "useradd", "--system", "--user-group", "--no-create-home", "--home-dir", s.Home(), "--shell", "/usr/sbin/nologin", s.ID); err != nil {
		os.Remove(s.Home())
		return err
	}
	return nil
}
func contentDir(s Site, path string, public bool) error {
	cred, err := s.identity()
	if err != nil {
		return err
	}
	group := int(cred.Gid)
	mode := os.FileMode(0700)
	if public {
		www, e := user.LookupGroup("www-data")
		if e != nil {
			return e
		}
		group, e = strconv.Atoi(www.Gid)
		if e != nil {
			return e
		}
		mode = 0750 | os.ModeSetgid
	}
	if err = os.Mkdir(path, 0700); err != nil {
		return err
	}
	if err = os.Chown(path, int(cred.Uid), group); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}
func starter(s Site) error {
	write := func(file, body string) error {
		if err := asSite(s, strings.NewReader(body), "/usr/bin/tee", file); err != nil {
			return err
		}
		return asSite(s, nil, "/usr/bin/chmod", "640", file)
	}
	html := "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>" + s.Domain + "</title><main><h1>" + s.Domain + "</h1><p>This site is ready for your files.</p></main></html>"
	switch s.Kind {
	case "static":
		return write("index.html", html)
	case "php":
		return write("index.php", "<?php header('Content-Type: text/html; charset=utf-8'); ?>"+html)
	case "node":
		if s.Entry == "npm start" {
			if err := write("package.json", `{"private":true,"scripts":{"start":"node server.js"}}`); err != nil {
				return err
			}
			s.Entry = "server.js"
		}
		if i := strings.LastIndex(s.Entry, "/"); i > 0 {
			if err := asSite(s, nil, "/usr/bin/mkdir", "-p", s.Entry[:i]); err != nil {
				return err
			}
		}
		return write(s.Entry, `import("node:http").then(http => http.createServer((req,res) => {
  res.setHeader("Content-Type", "text/html; charset=utf-8");
  res.end('`+html+`');
}).listen(Number(process.env.PORT), "127.0.0.1"));
`)
	case "python":
		if err := asSite(s, nil, "/usr/bin/python3", "-m", "venv", "--system-site-packages", s.Home()+"/venv"); err != nil {
			return err
		}
		module, call, _ := strings.Cut(s.Entry, ":")
		file := strings.ReplaceAll(module, ".", "/") + ".py"
		if i := strings.LastIndex(file, "/"); i > 0 {
			if err := asSite(s, nil, "/usr/bin/mkdir", "-p", file[:i]); err != nil {
				return err
			}
		}
		return write(file, "def "+call+"(environ, start_response):\n    start_response('200 OK', [('Content-Type', 'text/html; charset=utf-8')])\n    return [b'"+html+"']\n")
	}
	return nil
}
func ensureDir(path string, mode os.FileMode) error {
	if exists(path) {
		return nil
	}
	if err := os.MkdirAll(path, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}
func (m *Manager) create(s Site, r Request) (err error) {
	if err = m.ensure("nginx"); err != nil {
		return err
	}
	if err = m.prepare(&s); err != nil {
		return err
	}
	if err = ensureDir(homes, 0711); err != nil {
		return err
	}
	if err = ensureDir(challenges, 0755); err != nil {
		return err
	}
	if exists(s.vhost()) || exists(units+s.Unit()) || (s.PHP() && exists(s.pool())) {
		return errors.New("configuration name already in use")
	}
	m.step("Creating an isolated account")
	if err = makeHome(s); err != nil {
		return err
	}
	committed := false
	defer func() {
		if err == nil || committed {
			return
		}
		if exists(s.vhost()) {
			err = errors.Join(err, replace(s.vhost(), "", checkNginx))
		}
		if s.App() {
			_ = stopApp(s)
		}
		err = errors.Join(err, removeRuntime(s))
		if s.Database {
			err = errors.Join(err, m.dropDB(s))
		}
		err = errors.Join(err, run(nil, "userdel", s.ID), os.RemoveAll(s.Home()))
	}()
	if s.Kind == "python" {
		if err = contentDir(s, s.Home()+"/venv", false); err != nil {
			return err
		}
	}
	if err = contentDir(s, s.Root(), !s.App()); err != nil {
		return err
	}
	if err = contentDir(s, s.Home()+"/tmp", false); err != nil {
		return err
	}
	if s.Kind == "wordpress" || r.Database {
		m.step("Preparing the database")
		if err = m.makeDB(s); err != nil {
			return err
		}
		s.Database = true
	}
	if s.Kind == "wordpress" {
		err = m.wordpress(s, r)
	} else {
		err = starter(s)
	}
	if err != nil {
		return err
	}
	m.step("Testing the runtime and Nginx configuration")
	if err = setupRuntime(s); err != nil {
		return err
	}
	if err = publish(s); err != nil {
		return err
	}
	if err = m.save(s); err != nil {
		return err
	}
	committed = true
	if r.TLS {
		old := s
		if err = m.certificate(&s, s.Email); err != nil {
			return fmt.Errorf("site created with HTTP. %w", err)
		}
		return m.update(old, s)
	}
	return nil
}
func (m *Manager) execute(r Request) (string, error) {
	if r.Action == "install" {
		return "", m.ensure(r.Module)
	}
	if r.Action == "create" {
		s, e := m.plan(r)
		if e != nil {
			return "", e
		}
		return s.ID, m.create(s, r)
	}
	s, err := m.site(r.ID)
	if err != nil {
		return "", err
	}
	return s.ID, m.change(s, r)
}
func (m *Manager) change(s Site, r Request) error {
	old := s
	switch r.Action {
	case "delete", "drop", "restore", "remove-backup":
		if r.Confirm != s.Domain {
			return errors.New("type the exact primary domain to confirm")
		}
	}
	switch r.Action {
	case "pause", "resume":
		s.Paused = r.Action == "pause"
		if s.App() && !s.Paused {
			if err := setupRuntime(s); err != nil {
				return err
			}
		}
		if err := m.update(old, s); err != nil {
			return err
		}
		if s.App() && s.Paused {
			return stopApp(s)
		}
		return nil
	case "repair":
		if s.Kind != "wordpress" {
			return errors.New("select a WordPress website")
		}
		if _, err := m.backup(s); err != nil {
			return err
		}
		m.step("Restoring Nginx file access")
		return repairPublic(s, s.Root())
	case "restart":
		if s.Paused {
			return errors.New("resume this site first")
		}
		if s.PHP() {
			return reloadPHP(s.Runtime)
		}
		if !s.App() {
			return checkNginx()
		}
		return setupRuntime(s)
	case "runtime":
		return m.changeRuntime(s, r)
	case "dependencies":
		if !s.App() {
			return errors.New("choose a Node.js or Python app")
		}
		m.step("Installing dependencies as the site user")
		args := []string{"--quiet", "--wait", "--pipe", "--collect", "-p", "MemoryMax=192M", "-p", "NoNewPrivileges=yes", "-p", "PrivateTmp=yes", "-p", "ProtectSystem=strict", "-p", "ReadWritePaths=" + s.Home(), "-p", "RuntimeMaxSec=600", "--uid=" + s.ID, "--gid=" + s.ID, "--working-directory=" + s.Root(), "--setenv=HOME=" + s.Root(), "--setenv=PATH=" + s.nodeBin() + ":/usr/bin:/bin", "--"}
		if s.Kind == "node" {
			args = append(args, s.nodeBin()+"/npm", "install", "--omit=dev", "--no-audit", "--no-fund")
		} else {
			args = append(args, s.Home()+"/venv/bin/python", "-m", "pip", "install", "-r", "requirements.txt")
		}
		if err := run(nil, "systemd-run", args...); err != nil {
			return errors.New("dependency install failed. Check the package manifest and available memory")
		}
		return setupRuntime(s)
	case "domains":
		if err := m.names(&s, s.Domain, r.Aliases); err != nil {
			return err
		}
		if !s.TLS {
			return m.update(old, s)
		}
		if extra := aliasChallenge(old, s); extra != "" {
			if err := replace(old.vhost(), nginx(old)+extra, checkNginx); err != nil {
				return err
			}
		}
		if err := m.certificate(&s, s.Email); err != nil {
			return errors.Join(err, publish(old))
		}
		if err := m.update(old, s); err != nil {
			return errors.Join(err, publish(old))
		}
		return nil
	case "ssl":
		if err := m.certificate(&s, r.Email); err != nil {
			return err
		}
		return m.update(old, s)
	case "database":
		if s.Database {
			return errors.New("this site already has a database")
		}
		if err := m.makeDB(s); err != nil {
			return err
		}
		s.Database = true
		if err := m.save(s); err != nil {
			return errors.Join(err, m.dropDB(s))
		}
		return nil
	case "rotate":
		return m.rotate(s)
	case "drop":
		if !s.Database || s.Kind == "wordpress" {
			return errors.New("database removal unavailable")
		}
		if _, err := m.backup(s); err != nil {
			return err
		}
		if err := m.dropDB(s); err != nil {
			return err
		}
		s.Database = false
		return m.save(s)
	case "backup":
		_, err := m.backup(s)
		return err
	case "restore":
		return m.restore(s, r.Backup)
	case "remove-backup":
		if !backupID.MatchString(r.Backup) {
			return errors.New("invalid backup")
		}
		return os.RemoveAll(m.archive(s, r.Backup))
	case "delete":
		if _, err := m.backup(s); err != nil {
			return err
		}
		m.step("Removing website configuration")
		if err := replace(s.vhost(), "", checkNginx); err != nil {
			return err
		}
		if err := removeRuntime(s); err != nil {
			_ = publish(s)
			return err
		}
		if s.TLS {
			if err := transient("/usr/bin/certbot", "delete", "--non-interactive", "--cert-name", "maxpanel-"+s.ID); err != nil {
				return err
			}
		}
		if s.Database {
			if err := m.dropDB(s); err != nil {
				return err
			}
		}
		if err := run(nil, "userdel", s.ID); err != nil {
			return err
		}
		if err := os.RemoveAll(s.Home()); err != nil {
			return err
		}
		return os.Remove(m.path(s.ID))
	}
	return errors.New("unsupported site operation")
}
