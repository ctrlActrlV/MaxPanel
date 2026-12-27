package hosting

import (
	"encoding/pem"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCertificateState(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	leaf := server.Certificate()
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	name := leaf.DNSNames[0]
	for _, tc := range []struct {
		when  time.Time
		names []string
		want  string
	}{
		{leaf.NotBefore, []string{name}, "current"},
		{leaf.NotBefore.Add(-time.Second), []string{name}, "future"},
		{leaf.NotAfter, []string{name}, "expired"},
		{leaf.NotAfter.Add(-time.Hour), []string{name, "uncovered.invalid"}, "mismatch"},
	} {
		state, expiry := certificateState(data, tc.names, tc.when)
		if state != tc.want || expiry != leaf.NotAfter.UTC().Format(time.RFC3339) {
			t.Errorf("%s: got %q, expiry %q", tc.want, state, expiry)
		}
	}
	for _, bad := range [][]byte{nil, data[:32], pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("invalid")})} {
		if got, expiry := certificateState(bad, nil, time.Now()); got != "unreadable" || expiry != "" {
			t.Errorf("malformed certificate: %q %q", got, expiry)
		}
	}
}

func TestRenewalTimer(t *testing.T) {
	for input, want := range map[string]string{
		"": "unknown",
		"LoadState=not-found\nActiveState=inactive":                    "unknown",
		"LoadState=loaded\nActiveState=failed":                         "inactive",
		"LoadState=loaded\nActiveState=active\nUnitFileState=disabled": "not_enabled",
		"ActiveState=active\nUnitFileState=enabled\nLoadState=loaded":  "active",
	} {
		if got := renewalTimer(input); got != want {
			t.Errorf("%q: got %q, want %q", input, got, want)
		}
	}
}
