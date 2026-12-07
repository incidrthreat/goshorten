package auth

import "testing"

func TestSessionsInvalidatedBy(t *testing.T) {
	admin, user := "admin", "user"
	yes, no := true, false

	cases := []struct {
		name      string
		oldRole   string
		oldActive bool
		params    UpdateUserParams
		want      bool
	}{
		{"demote admin", "admin", true, UpdateUserParams{Role: &user}, true},
		{"promote user", "user", true, UpdateUserParams{Role: &admin}, true},
		{"same role", "admin", true, UpdateUserParams{Role: &admin}, false},
		{"deactivate", "user", true, UpdateUserParams{IsActive: &no}, true},
		{"already inactive", "user", false, UpdateUserParams{IsActive: &no}, false},
		{"reactivate", "user", false, UpdateUserParams{IsActive: &yes}, false},
		{"name only", "admin", true, UpdateUserParams{}, false},
	}
	for _, c := range cases {
		if got := sessionsInvalidatedBy(c.oldRole, c.oldActive, c.params); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
