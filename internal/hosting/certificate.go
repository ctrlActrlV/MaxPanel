package hosting

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"io"
	"os"
	"strings"
	"time"

	"github.com/max-panel/max-panel/internal/command"
)

// This is local evidence, not a public DNS or trust-chain check.
type certificateStatus struct {
	State   string `json:"state"`
	Expires string `json:"expires,omitempty"`
	Timer   string `json:"timer"`
}

func inspectCertificate(ctx context.Context, site Site) certificateStatus {
	status := certificateStatus{State: "unreadable", Timer: "unknown"}
	unit, err := command.Run(ctx, 2*time.Second, "systemctl", "show", "certbot.timer", "--property=LoadState,ActiveState,UnitFileState")
	if err == nil {
		status.Timer = renewalTimer(unit)
	}

	file, err := os.Open("/etc/letsencrypt/live/maxpanel-" + site.ID + "/cert.pem")
	if err != nil {
		return status
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err != nil {
		return status
	}
	status.State, status.Expires = certificateState(data, site.names(), time.Now())
	return status
}

func renewalTimer(unit string) string {
	props := make(map[string]string)
	for _, line := range strings.Split(unit, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			props[key] = value
		}
	}
	switch {
	case props["LoadState"] != "loaded" || props["ActiveState"] == "":
		return "unknown"
	case props["ActiveState"] != "active":
		return "inactive"
	case props["UnitFileState"] != "enabled":
		return "not_enabled"
	default:
		return "active"
	}
}

func certificateState(data []byte, names []string, now time.Time) (string, string) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return "unreadable", ""
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "unreadable", ""
	}
	expiry := cert.NotAfter.UTC().Format(time.RFC3339)
	switch {
	case now.Before(cert.NotBefore):
		return "future", expiry
	case !now.Before(cert.NotAfter):
		return "expired", expiry
	}
	for _, name := range names {
		if cert.VerifyHostname(name) != nil {
			return "mismatch", expiry
		}
	}
	return "current", expiry
}
