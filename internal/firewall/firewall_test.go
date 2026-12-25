package firewall

import "testing"

func TestParseStatus(t *testing.T) {
	sample := `Status: active

     To                         Action      From
     --                         ------      ----
[ 1] 22/tcp                     ALLOW IN    Anywhere
[ 2] 443/tcp                    ALLOW IN    Anywhere
`
	st := ParseStatus(sample)
	if !st.Active {
		t.Fatal("expected firewall to be active")
	}
	if len(st.Rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(st.Rules))
	}
	if st.Rules[0].Number != 1 || st.Rules[1].Number != 2 {
		t.Fatalf("unexpected rule numbers: %+v", st.Rules)
	}
}

func TestProtections(t *testing.T) {
	for _, rule := range []string{"2222/tcp ALLOW IN Anywhere", "9443 ALLOW IN Anywhere", "OpenSSH ALLOW", "1000:9000/tcp ALLOW"} {
		if !protected(rule, 9443, 2222) {
			t.Error(rule)
		}
	}
	if protected("443/tcp ALLOW IN Anywhere", 9443, 2222) {
		t.Fatal("normal rule is not protected")
	}
	rules := "ufw allow 2222/tcp\nufw allow 9443/tcp\n"
	if !readyToEnable(rules, 9443, 2222) || readyToEnable(rules, 8443, 2222) || readyToEnable(rules+"ufw deny 22/tcp", 9443, 2222) {
		t.Fatal("check port rules before enabling")
	}
}
