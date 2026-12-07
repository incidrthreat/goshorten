package integration

import (
	"context"
	"testing"
	"time"

	"github.com/incidrthreat/goshorten/backend/auth"
)

// TestRoleChangeRevokesSessions verifies that demoting or deactivating a user
// revokes their live sessions, so old JWTs stop working immediately.
func TestRoleChangeRevokesSessions(t *testing.T) {
	pgStore, authStore, _ := setup(t)
	defer pgStore.Pool.Close()
	ctx := context.Background()

	newSession := func(userID int64) string {
		t.Helper()
		id, err := auth.GenerateSessionID()
		if err != nil {
			t.Fatal(err)
		}
		if err := authStore.CreateSession(ctx, id, userID, "127.0.0.1", "test", "test", time.Now().Add(time.Hour)); err != nil {
			t.Fatalf("create session: %v", err)
		}
		return id
	}
	valid := func(id string) bool {
		t.Helper()
		ok, err := authStore.ValidateSession(ctx, id)
		if err != nil {
			t.Fatalf("validate session: %v", err)
		}
		return ok
	}

	u := makeUser(t, authStore, "revoke-role")
	admin, user := "admin", "user"
	if _, err := authStore.UpdateUser(ctx, u.ID, auth.UpdateUserParams{Role: &admin}); err != nil {
		t.Fatalf("promote: %v", err)
	}

	// Renaming does not touch sessions.
	s1 := newSession(u.ID)
	name := "Renamed"
	if _, err := authStore.UpdateUser(ctx, u.ID, auth.UpdateUserParams{Name: &name}); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if !valid(s1) {
		t.Fatal("rename revoked the session; it should not")
	}

	// Demotion revokes.
	if _, err := authStore.UpdateUser(ctx, u.ID, auth.UpdateUserParams{Role: &user}); err != nil {
		t.Fatalf("demote: %v", err)
	}
	if valid(s1) {
		t.Fatal("session still valid after demotion")
	}

	// Deactivation revokes.
	s2 := newSession(u.ID)
	inactive := false
	if _, err := authStore.UpdateUser(ctx, u.ID, auth.UpdateUserParams{IsActive: &inactive}); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	if valid(s2) {
		t.Fatal("session still valid after deactivation")
	}

	// Unknown user returns (nil, nil) as before.
	if got, err := authStore.UpdateUser(ctx, -1, auth.UpdateUserParams{Name: &name}); err != nil || got != nil {
		t.Fatalf("update missing user = (%v, %v), want (nil, nil)", got, err)
	}
}
