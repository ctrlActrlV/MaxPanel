package services

import (
	"bufio"

	"context"
	"errors"
	"github.com/max-panel/max-panel/internal/command"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var validUnitName = regexp.MustCompile(`^[a-zA-Z0-9@._:-]+$`)

type ServiceInfo struct {
	Name        string `json:"name"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Protected   bool   `json:"protected"`
	Description string `json:"description"`
}

func ValidateUnitName(name string) error {
	if !strings.HasSuffix(name, ".service") || len(name) <= len(".service") {
		return errors.New("choose a .service unit")
	}
	if name == "" || len(name) > 128 || !validUnitName.MatchString(name) {
		return errors.New("invalid systemd service name")
	}
	if strings.HasPrefix(name, "-") {
		return errors.New("invalid systemd service name")
	}
	return nil
}

func List(ctx context.Context) ([]ServiceInfo, error) {
	out, err := command.Run(ctx, 5*time.Second, "systemctl", "list-units", "--type=service", "--all", "--no-pager", "--no-legend", "--plain", "--full")
	if err != nil {
		return nil, err
	}

	var list []ServiceInfo
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		list = append(list, ServiceInfo{
			Name: fields[0], Protected: protected(fields[0]) || fields[1] != "loaded",
			Load:        fields[1],
			Active:      fields[2],
			Sub:         fields[3],
			Description: desc,
		})
	}
	return list, sc.Err()
}

func protected(name string) bool {
	if ValidateUnitName(name) != nil {
		return true
	}
	base := strings.TrimSuffix(name, ".service")
	for _, prefix := range []string{"systemd-", "user@", "ssh@", "sshd@", "networking@", "ifup@", "getty@", "serial-getty@"} {
		if strings.HasPrefix(base, prefix) {
			return true
		}
	}
	switch base {
	case "ssh", "sshd", "maxpanel", "dbus", "networking", "NetworkManager", "ufw", "firewalld", "nftables", "reboot", "halt", "poweroff", "rescue", "emergency", "shutdown", "kexec", "init", "sudo", "polkit":
		return true
	}
	return false
}

func Action(ctx context.Context, name, action string) error {
	if err := ValidateUnitName(name); err != nil {
		return err
	}
	switch action {
	case "start", "stop", "restart", "reload":
	default:
		return errors.New("unsupported service action")
	}
	if protected(name) {
		return errors.New("manage this system service over SSH")
	}
	units, err := List(ctx)
	if err != nil {
		return err
	}
	for _, unit := range units {
		if unit.Name == name && !unit.Protected {
			_, err = command.Run(ctx, 15*time.Second, "systemctl", action, "--", name)
			return err
		}
	}
	return errors.New("choose a loaded service")
}

func Logs(ctx context.Context, name string, lines int) (string, error) {
	if err := ValidateUnitName(name); err != nil {
		return "", err
	}
	if lines <= 0 || lines > 200 {
		lines = 80
	}
	return command.Run(ctx, 5*time.Second, "journalctl", "-u", name, "-n", strconv.Itoa(lines), "--no-pager", "--output=short-iso")
}
