package auth

import "testing"

func TestPasswordHash(t *testing.T) {
	h := HashPassword("correct horse battery")
	if h == HashPassword("correct horse battery") {
		t.Error("two hashes of one password are equal")
	}
	if !checkPassword(h, "correct horse battery") {
		t.Error("the right password was refused")
	}
	for _, bad := range []string{"", "correct horse batterx", "correct horse battery "} {
		if checkPassword(h, bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, broken := range []string{"", "x", "$argon2id$v=19$m=1,t=0,p=0$$", "$argon2id$v=19$m=19456,t=2,p=1$!!$!!"} {
		if checkPassword(broken, "") {
			t.Errorf("hash %q accepts an empty password", broken)
		}
	}
}

func TestPasswordRules(t *testing.T) {
	for pass, ok := range map[string]bool{
		"": false, "elevenchars": false, "twelve chars": true, "aaaaaaaaaaaaaaaa": false, "password1234": false, "adminadmin12": false,
	} {
		if err := CheckNewPassword("admin", pass); (err == nil) != ok {
			t.Errorf("%q: %v", pass, err)
		}
	}
}
