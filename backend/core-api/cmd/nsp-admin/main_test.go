package main

import "testing"

func TestPasswordRules(t *testing.T) {
	for pw, ok := range map[string]bool{
		"password":                     false,
		"short":                        false,
		"PasswordPassword":             false,
		"correct horse battery staple": true,
		"Tr0ub4dor&3-long":             true,
	} {
		if err := checkPassword(pw); (err == nil) != ok {
			t.Errorf("%q: %v", pw, err)
		}
	}
}
