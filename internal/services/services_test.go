package services

import "testing"

func TestServiceBoundaries(t *testing.T) {
	for _, name := range []string{"ssh.service", "sshd.service", "maxpanel.service", "user@0.service", "systemd-logind.service", "reboot.target", "--help", " a.service", "*.service", "../abc.service"} {
		if !protected(name) {
			t.Errorf("%q must be read only", name)
		}
	}
	if protected("nginx.service") || protected("worker@1.service") {
		t.Fatal("application services should be manageable")
	}
}
