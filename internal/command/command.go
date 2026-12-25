package command

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Drain excess output without keeping unbounded service logs in panel memory.
type output struct {
	buf       bytes.Buffer
	truncated bool
}

func (o *output) Write(p []byte) (int, error) {
	count := min(len(p), 256*1024-o.buf.Len())
	if count < len(p) {
		o.truncated = true
	}
	_, _ = o.buf.Write(p[:count])
	return len(p), nil
}

func Run(ctx context.Context, limit time.Duration, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c := exec.CommandContext(ctx, bin, args...)
	c.Env = append(c.Environ(), "LC_ALL=C", "SYSTEMD_COLORS=0", "SYSTEMD_PAGER=cat")
	c.WaitDelay = time.Second
	var stdout, stderr output
	c.Stdout = &stdout
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return "", errors.New(bin + " timed out. Refresh before retrying.")
		}
		if msg := strings.TrimSpace(stderr.buf.String()); msg != "" {
			return "", errors.New(msg[:min(500, len(msg))])
		}
		return "", err
	}
	if stdout.truncated {
		if bin != "journalctl" {
			return "", errors.New(bin + " output exceeded 256 KiB")
		}
		return stdout.buf.String() + "\n[output limited to 256 KiB]", nil
	}
	return stdout.buf.String(), nil
}
