package firewall

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/max-panel/max-panel/internal/command"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var numberedRuleRe = regexp.MustCompile(`^\[\s*(\d+)\]\s+(.+)$`)

type Rule struct {
	Number    int    `json:"number"`
	Protected bool   `json:"protected"`
	Raw       string `json:"raw"`
}

type Status struct {
	Problem   string `json:"problem,omitempty"`
	PanelPort int    `json:"panel_port"`
	SSHPort   int    `json:"ssh_port"`
	Available bool   `json:"available"`
	Active    bool   `json:"active"`
	RawStatus string `json:"raw_status"`
	Rules     []Rule `json:"rules"`
}

func GetStatus(ctx context.Context, panel, ssh int) Status {
	if _, err := exec.LookPath("ufw"); err != nil {
		return Status{Available: false, RawStatus: "ufw not installed"}
	}
	text, err := command.Run(ctx, 5*time.Second, "ufw", "status", "numbered")
	if err != nil {
		return Status{Available: true, Problem: err.Error()}
	}
	st := ParseStatus(text)
	if !strings.HasPrefix(st.RawStatus, "Status: active") && !strings.HasPrefix(st.RawStatus, "Status: inactive") {
		st.Problem = "Unable to determine UFW state."
	}
	st.PanelPort, st.SSHPort = panel, ssh
	for i, r := range st.Rules {
		st.Rules[i].Protected = protected(r.Raw, panel, ssh)
	}
	return st
}

func ParseStatus(text string) Status {
	st := Status{
		Available: true,
		RawStatus: strings.TrimSpace(text),
	}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "Status:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "Status:"))
			st.Active = strings.EqualFold(val, "active")
			continue
		}
		if m := numberedRuleRe.FindStringSubmatch(line); len(m) == 3 {
			num, err := strconv.Atoi(m[1])
			if err == nil {
				st.Rules = append(st.Rules, Rule{
					Number: num,
					Raw:    strings.TrimSpace(m[2]),
				})
			}
		}
	}
	return st
}

func AddRule(ctx context.Context, action string, port int, proto string, panel, ssh int) error {
	switch action {
	case "allow", "deny":
	default:
		return errors.New("action must be allow or deny")
	}
	if port < 1 || port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	spec := strconv.Itoa(port)
	switch proto {
	case "tcp", "udp":
		spec = fmt.Sprintf("%d/%s", port, proto)
	case "", "any":
	default:
		return errors.New("protocol must be tcp, udp, or any")
	}

	if action == "deny" && proto != "udp" && (port == ssh || port == 22 || port == panel) {
		return errors.New("SSH and panel ports are protected")
	}
	_, err := command.Run(ctx, 10*time.Second, "ufw", action, spec)
	return err
}

// Profiles, ranges and other compound rules need inspection from the server.
func protected(raw string, panel, ssh int) bool {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return true
	}
	port, protocol, _ := strings.Cut(fields[0], "/")
	n, err := strconv.Atoi(port)
	return err != nil || (protocol != "udp" && (n == 22 || n == ssh || n == panel))
}

func DeleteRule(ctx context.Context, number int, raw string, panel, ssh int) error {
	if number < 1 || number > 10000 || raw == "" || protected(raw, panel, ssh) {
		return errors.New("choose an unprotected rule")
	}
	st := GetStatus(ctx, panel, ssh)
	if st.Problem == "" && st.Active {
		for _, r := range st.Rules {
			if r.Number == number && r.Raw == raw && !r.Protected {
				_, err := command.Run(ctx, 10*time.Second, "ufw", "--force", "delete", strconv.Itoa(number))
				return err
			}
		}
	}
	return errors.New("firewall rules changed or unavailable. Refresh before deleting")
}

func readyToEnable(text string, panel, ssh int) bool {
	allowed := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "ufw" {
			continue
		}
		if fields[1] != "allow" && fields[1] != "limit" {
			return false
		}
		if len(fields) >= 3 {
			allowed[fields[2]] = true
		}
	}
	for _, port := range []int{panel, ssh} {
		n := strconv.Itoa(port)
		if !allowed[n] && !allowed[n+"/tcp"] {
			return false
		}
	}
	return true
}

// ToggleTimeout leaves time for UFW to initialize both protocol families on slow CPUs.
const ToggleTimeout = 90 * time.Second

func SetEnabled(ctx context.Context, enable bool, panel, ssh int) error {
	args := []string{"disable"}
	if enable {
		rules, err := command.Run(ctx, 5*time.Second, "ufw", "show", "added")
		if err != nil {
			return err
		}
		if !readyToEnable(rules, panel, ssh) {
			return fmt.Errorf("allow SSH (%d/tcp) and MaxPanel (%d/tcp) before enabling. Review complex or deny rules over SSH", ssh, panel)
		}
		args = []string{"--force", "enable"}
	}
	_, err := command.Run(ctx, ToggleTimeout, "ufw", args...)
	return err
}
