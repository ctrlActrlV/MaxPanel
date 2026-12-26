package hosting

import (
	"errors"
	"os"
	"testing"
)

func TestSwapContent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		stage   bool
		fail    bool
		want    string
		recover bool
	}{
		{"activated", true, false, "restored", false},
		{"missing staging", false, false, "working", false},
		{"runtime failed", true, true, "working", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			root, staging, old := dir+"/public", dir+"/staging", dir+"/old"
			makeTree := func(path, version string) {
				t.Helper()
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path+"/index", []byte(version), 0600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(want string) {
				t.Helper()
				got, err := os.ReadFile(root + "/index")
				if err != nil || string(got) != want {
					t.Fatalf("site content = %q, want %q, err %v", got, want, err)
				}
			}
			makeTree(root, "working")
			if tc.stage {
				makeTree(staging, "restored")
			}
			failure := errors.New("runtime unavailable")
			recovered := false
			err := swapContent(root, staging, old, func() error {
				check("restored")
				if tc.fail {
					return failure
				}
				return nil
			}, func() error {
				check("working")
				recovered = true
				return nil
			})
			if (err != nil) != (tc.fail || !tc.stage) || errors.Is(err, failure) != tc.fail {
				t.Fatalf("unexpected activation result %v", err)
			}
			check(tc.want)
			if recovered != tc.recover || exists(old) {
				t.Fatalf("recovered = %t, previous directory left = %t", recovered, exists(old))
			}
		})
	}
}
