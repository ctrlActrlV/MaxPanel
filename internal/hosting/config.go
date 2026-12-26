package hosting

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (s Site) socket() string { return "/run/php/" + s.ID + "-" + s.Runtime + ".sock" }

// Let Certbot validate newly added aliases without exposing the existing
// site's content or sending visitors to a certificate that does not cover them.
func aliasChallenge(old, next Site) string {
	var added []string
	for _, alias := range next.Aliases {
		if !slices.Contains(old.Aliases, alias) {
			added = append(added, alias)
		}
	}
	if len(added) == 0 {
		return ""
	}
	return "server {\n    listen 80;\n    server_name " + strings.Join(added, " ") + ";\n" +
		"    location ^~ /.well-known/acme-challenge/ { root " + challenges + "; try_files $uri =404; }\n    location / { return 404; }\n}\n"
}

func nginx(s Site) string {
	names := strings.Join(s.names(), " ")
	// A managed vhost can become Nginx's default when the distro site is disabled.
	hosts := strings.ReplaceAll(strings.Join(s.names(), "|"), ".", "[.]")
	common := "    server_name " + names + ";\n    if ($host !~ ^(?:" + hosts + ")$) { return 404; }\n    location ^~ /.well-known/acme-challenge/ { root " + challenges + "; try_files $uri =404; }\n"
	head := "# Managed by MaxPanel " + s.ID + "\nserver {\n    listen 80;\n" + common
	if s.TLS {
		cert := "/etc/letsencrypt/live/maxpanel-" + s.ID + "/"
		head += "    location / { return 301 https://$host$request_uri; }\n}\nserver {\n    listen 443 ssl;\n" + common +
			"    ssl_certificate " + cert + "fullchain.pem;\n    ssl_certificate_key " + cert + "privkey.pem;\n    ssl_protocols TLSv1.2 TLSv1.3;\n"
	}
	if s.Paused {
		return head + "    location / { return 503; }\n}\n"
	}
	head += "    access_log /var/log/nginx/" + s.ID + ".access.log;\n    error_log /var/log/nginx/" + s.ID + ".error.log;\n" +
		"    client_max_body_size 32m;\n    location ~ /\\. { deny all; }\n"
	if s.App() || s.Kind == "proxy" {
		return head + `    location / {
        proxy_pass http://127.0.0.1:` + strconv.Itoa(s.Port) + `;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
    }
}
`
	}
	head += "    root " + s.Root() + ";\n    disable_symlinks on;\n" + `    location ~* (?:^|/)(?:wp-config\.php.*|composer\.(json|lock)|package(-lock)?\.json|.*\.(sql|ini|log|sh|bak|old|swp|phps|phtml|phar|tar|gz|zip|key|pem|p12|pfx|sqlite3?|db|dump|tgz|bz2|xz|7z)|.*~)$ { deny all; }
`
	if !s.PHP() {
		return head + `    index index.html index.htm;
    location ~* \.php { deny all; }
    location / { try_files $uri $uri/ =404; }
}
`
	}
	return head + `    index index.php index.html;
    location / { try_files $uri $uri/ /index.php?$query_string; }
    location ~* ^/(wp-content/uploads|uploads)/.*\.php { deny all; }
    location ~ \.php$ {
        try_files $uri =404;
        include fastcgi_params;
        fastcgi_param HTTP_PROXY "";
        fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;
        fastcgi_param HTTPS $https if_not_empty;
        fastcgi_pass unix:` + s.socket() + `;
    }
    location ~* \.php { deny all; }
}
`
}
func pool(s Site) string {
	return fmt.Sprintf(`[%[1]s]
user = %[1]s
group = %[1]s
listen = %[3]s
listen.owner = www-data
listen.group = www-data
listen.mode = 0660
pm = ondemand
pm.max_children = 2
pm.process_idle_timeout = 10s
pm.max_requests = 300
clear_env = yes
security.limit_extensions = .php
php_admin_value[memory_limit] = 96M
php_admin_value[upload_max_filesize] = 24M
php_admin_value[post_max_size] = 32M
php_admin_value[session.save_path] = %[2]s/tmp
php_admin_value[upload_tmp_dir] = %[2]s/tmp
php_admin_value[sys_temp_dir] = %[2]s/tmp
php_admin_flag[display_errors] = off
`, s.ID, s.Home(), s.socket())
}
func unit(s Site) string {
	bin := s.nodeBin()
	start := bin + "/node " + s.Entry
	if s.Entry == "npm start" {
		start = bin + "/npm start"
	}
	if s.Kind == "python" {
		start = s.Home() + "/venv/bin/python -m gunicorn --bind 127.0.0.1:" + strconv.Itoa(s.Port) + " --workers 1 " + s.Entry
	}
	return fmt.Sprintf(`[Unit]
Description=MaxPanel app %s
After=network.target

[Service]
User=%s
Group=%s
WorkingDirectory=%s
Environment=PORT=%d HOST=127.0.0.1 NODE_ENV=production PATH=%s:/usr/local/bin:/usr/bin:/bin
ExecStart=%s
Restart=on-failure
RestartSec=5
MemoryMax=160M
TasksMax=64
UMask=0077
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=%s
NoNewPrivileges=true
ProtectKernelTunables=true
ProtectControlGroups=true
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
`, s.Domain, s.ID, s.ID, s.Root(), s.Port, bin, start, s.Home())
}

// Keep the active configuration until the replacement has passed validation.
func replace(path, content string, apply func() error) error {
	old, err := os.ReadFile(path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return err
	}
	if content == "" {
		if missing {
			return nil
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	} else if err = atomicWrite(path, []byte(content), 0644); err != nil {
		return err
	}
	if err = apply(); err == nil {
		return nil
	}
	var restore error
	if missing {
		restore = os.Remove(path)
	} else {
		restore = atomicWrite(path, old, 0644)
	}
	if restore == nil {
		restore = apply()
	}
	return errors.Join(err, restore)
}
func checkNginx() error {
	check := exec.Command("nginx", "-t", "-q")
	var buf brief
	check.Stderr = &buf
	if err := check.Run(); err != nil {
		return fmt.Errorf("Nginx could not validate the configuration. %s", buf.value)
	}
	if strings.Contains(string(buf.value), "conflicting server name") {
		return errors.New("an Nginx server name conflicts with another virtual host. Remove the conflict before continuing")
	}
	return service("reload", "nginx")
}
func reloadPHP(version string) error {
	if err := run(nil, "/usr/sbin/php-fpm"+version, "-t"); err != nil {
		return err
	}
	return service("reload-or-restart", "php"+version+"-fpm")
}
func publish(s Site) error { return replace(s.vhost(), nginx(s), checkNginx) }
func setupRuntime(s Site) error {
	if s.PHP() {
		return replace(s.pool(), pool(s), func() error {
			if err := reloadPHP(s.Runtime); err != nil {
				return err
			}
			// A successful reload request can precede the new pool being ready.
			if !exists(s.pool()) {
				return nil
			}
			for i := 0; i < 100; i++ {
				if info, err := os.Stat(s.socket()); err == nil && info.Mode()&os.ModeSocket != 0 {
					return nil
				}
				time.Sleep(100 * time.Millisecond)
			}
			return fmt.Errorf("PHP %s did not start the dedicated pool. Check PHP-FPM logs", s.Runtime)
		})
	}
	if !s.App() {
		return nil
	}
	return replace(units+s.Unit(), unit(s), func() error {
		if err := run(nil, "systemctl", "daemon-reload"); err != nil {
			return err
		}
		if !exists(units + s.Unit()) {
			return nil
		}
		if err := service("enable", s.Unit()); err != nil {
			return err
		}
		if s.Paused {
			return stopApp(s)
		}
		if err := service("restart", s.Unit()); err != nil {
			return err
		}
		return waitApp(s)
	})
}
func waitApp(s Site) error {
	for i := 0; i < 50; i++ {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(s.Port), 200*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("the app did not listen on port %d. Check the entry point, dependencies and application log", s.Port)
}
func stopApp(s Site) error { return run(nil, "systemctl", "disable", "--now", s.Unit()) }
func removeRuntime(s Site) error {
	if s.PHP() {
		return replace(s.pool(), "", func() error { return reloadPHP(s.Runtime) })
	}
	if s.App() && exists(units+s.Unit()) {
		if err := stopApp(s); err != nil {
			return err
		}
		if err := os.Remove(units + s.Unit()); err != nil {
			return err
		}
		return run(nil, "systemctl", "daemon-reload")
	}
	return nil
}
func (m *Manager) certificate(s *Site, email string) error {
	if !validEmail(email) {
		return invalid("email", errors.New("provide a contact email"))
	}
	if err := m.ensure("certbot"); err != nil {
		return err
	}
	m.step("Validating DNS and requesting a certificate")
	args := []string{"/usr/bin/certbot", "certonly", "--non-interactive", "--agree-tos", "--email", email, "--webroot", "-w", challenges, "--cert-name", "maxpanel-" + s.ID, "--deploy-hook", "systemctl reload nginx", "--keep-until-expiring", "--renew-with-new-domains"}
	for _, name := range s.names() {
		args = append(args, "-d", name)
	}
	if err := transient(args...); err != nil {
		return fmt.Errorf("check DNS and public HTTP access for every domain, then retry HTTPS. %w", err)
	}
	s.TLS = true
	s.Email = email
	return nil
}
func (m *Manager) update(old, s Site) error {
	if err := publish(s); err != nil {
		return err
	}
	if err := m.save(s); err != nil {
		return errors.Join(err, publish(old))
	}
	return nil
}
func (m *Manager) changeRuntime(s Site, r Request) error {
	old := s
	if s.Kind == "proxy" {
		p, err := m.plan(Request{Kind: "proxy", Domain: "check-" + random(6) + ".invalid", Port: r.Port})
		if err != nil {
			return err
		}
		s.Port = p.Port
	} else if s.App() {
		e, err := entry(s.Kind, r.Entry)
		if err != nil {
			return err
		}
		s.Entry = e
		if s.Kind == "node" {
			if !validNode(r.Runtime) {
				return errors.New("choose a valid Node.js release")
			}
			s.Runtime = r.Runtime
		}
	} else if s.PHP() {
		if !phpVersion.MatchString(r.Runtime) {
			return errors.New("choose a valid PHP version")
		}
		s.Runtime = r.Runtime
	} else {
		return errors.New("this website does not use a runtime")
	}
	if err := m.prepare(&s); err != nil {
		return err
	}
	if err := setupRuntime(s); err != nil {
		return err
	}
	if err := m.update(old, s); err != nil {
		if s.App() {
			_ = setupRuntime(old)
		}
		if s.PHP() && s.Runtime != old.Runtime {
			_ = removeRuntime(s)
		}
		return err
	}
	if s.PHP() && s.Runtime != old.Runtime {
		if err := removeRuntime(old); err != nil {
			// replace restored the old pool on reload failure. Reconnect the
			// site to it before retiring the new pool.
			if !exists(old.pool()) || !exists(old.socket()) {
				return errors.Join(err, errors.New("previous pool unavailable. The new PHP version remains active"))
			}
			if rollback := m.update(s, old); rollback != nil {
				return errors.Join(err, rollback)
			}
			return errors.Join(err, removeRuntime(s))
		}
	}
	return nil
}
