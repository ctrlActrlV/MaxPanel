package auth

import (
	"testing"
	"time"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("StrongPass123!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("StrongPass123!", hash) {
		t.Fatal("expected valid password to verify")
	}
	if VerifyPassword("WrongPass123!", hash) {
		t.Fatal("expected invalid password to fail verification")
	}
}

func TestTOTPVerification(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret failed: %v", err)
	}
	now := time.Unix(1700000000, 0).UTC()
	uri := BuildOTPAuthURI("MAX Panel", "admin", secret)
	if uri == "" {
		t.Fatal("expected non-empty otpauth URI")
	}
	// The six least significant digits of the first SHA-1 example in RFC 6238.
	if step, ok := TOTPStep("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "287082", time.Unix(60, 0)); !ok || step != 1 {
		t.Fatal("valid authenticator code rejected")
	}
	if VerifyTOTP(secret, "123", now) {
		t.Fatal("short code must fail")
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(2, time.Minute)
	if !rl.Allow("1.2.3.4") || !rl.Allow("1.2.3.4") {
		t.Fatal("first two attempts should be allowed")
	}
	if rl.Allow("1.2.3.4") {
		t.Fatal("third attempt should be blocked")
	}
	rl.Reset("1.2.3.4")
	if !rl.Allow("1.2.3.4") {
		t.Fatal("attempt after reset should be allowed")
	}
}

func TestLegacyPassword(t *testing.T) {
	const hash = "pbkdf2_sha256$210000$Zml4dHVyZS1vbmx5LTEyMw$mkpAVnhwmwd18BzwNa8WcvgkIQ8Anwxr/ymwuKneOOE"
	if !VerifyPassword("old-test", hash) {
		t.Fatal("v0.1 credentials no longer work")
	}
	if _, err := HashPassword("old-test"); err == nil {
		t.Fatal("new password minimum was not enforced")
	}
}
