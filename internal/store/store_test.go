package store

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestSetupAtomic(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	token, err := ReadToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	user := AdminUser{Username: "owner", PasswordHash: "test-only"}
	var wg sync.WaitGroup
	var count atomic.Int32
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if st.CreateAdmin(token, user) == nil {
				count.Add(1)
			}
		}()
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal("expected exactly one successful setup")
	}
	st, err = Open(dir)
	if err != nil || !st.HasAdmin() || st.CanSetup(token) {
		t.Fatal("setup did not persist")
	}
	st.filePath = filepath.Join(dir, "missing", "state.json")
	user.Username = "newname"
	if st.SaveAdmin(user) == nil || st.GetAdmin().Username != "owner" {
		t.Fatal("failed write changed live state")
	}
}
func TestStateFailsClosed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := EnsurePrivate(dir); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "{}", "null", `{"admin":{}}`} {
		if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir); err == nil {
			t.Error("accepted incomplete state")
		}
	}
}

func TestOneTimeCodeState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := ReadToken(dir)
	user := AdminUser{Username: "tester", PasswordHash: "fixture", TOTPEnabled: true, TOTPSecret: "fixture"}
	if err := st.CreateAdmin(token, user); err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := st.ConsumeTOTP(user, 42)
			if err != nil {
				t.Error(err)
			}
			if ok {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatal("step must be accepted exactly once")
	}
	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []int64{41, 42} {
		if ok, err := st.ConsumeTOTP(user, step); ok || err != nil {
			t.Fatal("reused counter after restart")
		}
	}
	if ok, err := st.ConsumeTOTP(user, 43); !ok || err != nil {
		t.Fatal("next step rejected")
	}
	st.filePath = filepath.Join(dir, "absent", "state.json")
	if ok, err := st.ConsumeTOTP(user, 44); ok || err == nil || st.GetAdmin().LastTOTPStep != 43 {
		t.Fatal("failed write authorized a login")
	}
}
func TestPrivateState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "state.json"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("readable account state accepted")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivate(link); err == nil {
		t.Fatal("linked directory accepted")
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivate(dir); err == nil {
		t.Fatal("public data directory accepted")
	}
}
