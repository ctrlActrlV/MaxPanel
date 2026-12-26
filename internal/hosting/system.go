package hosting

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func exists(name string) bool       { _, err := os.Stat(name); return err == nil }
func available(command string) bool { _, err := exec.LookPath(command); return err == nil }
func (s Site) identity() (*syscall.Credential, error) {
	u, err := user.Lookup(s.ID)
	if err != nil {
		return nil, err
	}
	uid, e1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, e2 := strconv.ParseUint(u.Gid, 10, 32)
	if e1 != nil || e2 != nil || uid == 0 || gid == 0 {
		return nil, errors.New("invalid site account")
	}
	return &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{}}, nil
}
func (s Site) process(ctx context.Context, bin string, args ...string) (*exec.Cmd, error) {
	cred, err := s.identity()
	if err != nil {
		return nil, err
	}
	c := exec.CommandContext(ctx, bin, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Credential: cred, Setpgid: true}
	c.Dir = s.Root()
	c.Env = []string{"HOME=" + s.Root(), "USER=" + s.ID, "PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8", "PYTHONDONTWRITEBYTECODE=1"}
	c.WaitDelay = 2 * time.Second
	return c, nil
}

type brief struct{ value []byte }

func (b *brief) Write(p []byte) (int, error) {
	n := min(2048-len(b.value), len(p))
	b.value = append(b.value, p[:n]...)
	return len(p), nil
}
func run(input io.Reader, bin string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, bin, args...)
	c.Stdin = input
	c.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_MODE=a")
	var msg brief
	c.Stderr = &msg
	if err := c.Run(); err != nil {
		if input != nil {
			return fmt.Errorf("%s could not complete the request", filepath.Base(bin))
		}
		return fmt.Errorf("%s failed (%v). %s", filepath.Base(bin), err, strings.TrimSpace(string(msg.value)))
	}
	return nil
}
func asSite(s Site, input io.Reader, bin string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c, err := s.process(ctx, bin, args...)
	if err != nil {
		return err
	}
	c.Stdin = input
	if err := c.Run(); err != nil {
		return fmt.Errorf("site command %s failed (%v)", filepath.Base(bin), err)
	}
	return nil
}
func service(action, unit string) error { return run(nil, "systemctl", action, unit) }
func transient(args ...string) error {
	return run(nil, "systemd-run", append([]string{"--quiet", "--wait", "--pipe", "--collect", "-p", "MemoryMax=256M", "-p", "CPUQuota=80%", "--setenv=DEBIAN_FRONTEND=noninteractive", "--setenv=NEEDRESTART_MODE=a", "--"}, args...)...)
}
func phpVersions() []string {
	result := []string{}
	paths, _ := filepath.Glob("/usr/sbin/php-fpm8.*")
	for _, p := range paths {
		v := strings.TrimPrefix(p, "/usr/sbin/php-fpm")
		if phpVersion.MatchString(v) {
			result = append(result, v)
		}
	}
	slices.Reverse(result)
	return result
}
func nodeVersions() []string {
	versions := []string{}
	if exists("/usr/bin/node") {
		versions = append(versions, "system")
	}
	dirs, _ := filepath.Glob("/opt/maxpanel/node/[0-9]*/bin/node")
	for _, p := range dirs {
		v := strings.Split(strings.TrimPrefix(p, "/opt/maxpanel/node/"), "/")[0]
		if nodeMajor.MatchString(v) {
			versions = append(versions, v)
		}
	}
	return versions
}
func (s Site) nodeBin() string {
	if s.Runtime == "" || s.Runtime == "system" {
		return "/usr/bin"
	}
	return "/opt/maxpanel/node/" + s.Runtime + "/bin"
}
func databaseClient() string {
	if available("mariadb") {
		return "mariadb"
	}
	return "mysql"
}
func modules() map[string]bool {
	return map[string]bool{
		"nginx":    available("nginx"),
		"php":      len(phpVersions()) > 0,
		"database": available(databaseClient()) && (available("mysqld") || available("mariadbd")),
		"node":     exists("/usr/bin/node") && exists("/usr/bin/npm"),
		"python":   exists("/usr/bin/python3") && available("gunicorn") && exists("/usr/share/python-wheels"),
		"certbot":  available("certbot"),
		"redis":    available("redis-server"),
		"docker":   available("docker"),
	}
}
func (m *Manager) packages(names ...string) error {
	if !available("apt-get") {
		return errors.New("this server needs APT to install missing packages")
	}
	m.step("Installing " + strings.Join(names, ", "))
	if err := transient("/usr/bin/apt-get", "-o", "Acquire::Retries=2", "update", "-qq"); err != nil {
		return err
	}
	return transient(append([]string{"/usr/bin/apt-get", "-o", "DPkg::Lock::Timeout=120", "install", "-y", "--no-install-recommends"}, names...)...)
}
func (m *Manager) ensure(module string) error {
	present, ok := modules()[module]
	if !ok {
		return errors.New("unknown hosting component")
	}
	if !present {
		packages := map[string][]string{
			"nginx":    {"nginx", "ca-certificates"},
			"node":     {"nodejs", "npm"},
			"php":      {"php-fpm", "php-cli", "php-mysql", "php-xml", "php-gd", "php-curl", "php-zip", "php-mbstring"},
			"python":   {"python3", "python3-venv", "gunicorn"},
			"database": {"mariadb-server", "mariadb-client"},
			"certbot":  {"certbot"},
			"redis":    {"redis-server"},
			"docker":   {"docker.io"},
		}
		if module == "database" && exists("/var/lib/mysql/mysql") {
			return errors.New("existing database installation detected. Repair its client or service first")
		}
		if err := m.packages(packages[module]...); err != nil {
			return err
		}
		if module == "database" && exists("/etc/mysql/mariadb.conf.d") {
			path := "/etc/mysql/mariadb.conf.d/99-maxpanel.cnf"
			if !exists(path) {
				if err := atomicWrite(path, []byte("[mysqld]\nbind-address=127.0.0.1\ninnodb_buffer_pool_size=32M\nkey_buffer_size=4M\nmax_connections=20\ntable_open_cache=128\nperformance_schema=OFF\n"), 0644); err != nil {
					return err
				}
				if err := service("restart", "mariadb"); err != nil {
					_ = os.Remove(path)
					_ = service("restart", "mariadb")
					return err
				}
			}
		}
	}
	units := map[string]string{"nginx": "nginx", "database": "mariadb", "redis": "redis-server", "docker": "docker", "certbot": "certbot.timer"}
	if module == "database" && !available("mariadbd") {
		units["database"] = "mysql"
	}
	if unit := units[module]; unit != "" {
		return run(nil, "systemctl", "enable", "--now", unit)
	}
	return nil
}

func (m *Manager) prepare(s *Site) error {
	if s.PHP() {
		versions := phpVersions()
		if s.Runtime == "" && len(versions) == 0 {
			if err := m.ensure("php"); err != nil {
				return err
			}
			versions = phpVersions()
		}
		if s.Runtime != "" && !slices.Contains(versions, s.Runtime) {
			if err := m.installPHP(s.Runtime); err != nil {
				return invalid("runtime", err)
			}
			versions = phpVersions()
		}
		if len(versions) == 0 {
			return errors.New("PHP-FPM unavailable")
		}
		if s.Runtime == "" {
			s.Runtime = versions[0]
		}
		if !slices.Contains(versions, s.Runtime) {
			return invalid("runtime", errors.New("selected PHP-FPM version is not installed"))
		}
		if s.Kind == "wordpress" {
			packages := []string{}
			for _, ext := range []string{"mysqli", "curl", "mbstring", "dom", "gd", "zip"} {
				if !exists("/etc/php/" + s.Runtime + "/mods-available/" + ext + ".ini") {
					pkg := map[string]string{"mysqli": "mysql", "dom": "xml"}[ext]
					if pkg == "" {
						pkg = ext
					}
					packages = append(packages, "php"+s.Runtime+"-"+pkg)
				}
			}
			if !exists("/usr/bin/php" + s.Runtime) {
				packages = append(packages, "php"+s.Runtime+"-cli")
			}
			if !available("curl") {
				packages = append(packages, "curl", "ca-certificates")
			}
			if len(packages) > 0 {
				return m.packages(packages...)
			}
		}
	}
	if s.App() {
		if s.Kind == "node" && s.Runtime != "" && s.Runtime != "system" {
			if !slices.Contains(nodeVersions(), s.Runtime) {
				if err := m.installNode(*s); err != nil {
					return invalid("runtime", err)
				}
			}
		} else if err := m.ensure(s.Kind); err != nil {
			return err
		}
		if s.Kind == "node" && s.Runtime == "" {
			s.Runtime = "system"
		}
		if s.Kind == "python" {
			s.Runtime = "python3"
		}
		if s.Port == 0 {
			sites, err := m.sites()
			if err != nil {
				return err
			}
			used := map[int]bool{m.panel: true, m.ssh: true}
			for _, other := range sites {
				used[other.Port] = true
			}
			for p := 18000; p < 20000; p++ {
				if used[p] {
					continue
				}
				ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(p))
				if err == nil {
					ln.Close()
					s.Port = p
					break
				}
			}
			if s.Port == 0 {
				return errors.New("no application ports available")
			}
		}
	}
	return nil
}
