package models

import "testing"

func TestOnlyCandidate(t *testing.T) {
	var none *User
	if none.OnlyCandidate() {
		t.Error("a guest counts as a candidate")
	}
	for _, tc := range []struct {
		roles []string
		want  bool
	}{
		{nil, true},
		{[]string{RoleCandidate}, true},
		{[]string{RoleCandidate, RoleProctor}, false},
		{[]string{RoleEvaluator}, false},
		{[]string{RolePartner}, false},
		{[]string{RoleManager}, false},
		{[]string{RoleAdmin}, false},
	} {
		if got := (&User{Roles: tc.roles}).OnlyCandidate(); got != tc.want {
			t.Errorf("roles %v: OnlyCandidate = %v, want %v", tc.roles, got, tc.want)
		}
	}
}
