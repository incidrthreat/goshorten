package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/incidrthreat/goshorten/backend/auth"
	pb "github.com/incidrthreat/goshorten/backend/pb"
	"github.com/incidrthreat/goshorten/backend/ratelimit"
	"github.com/incidrthreat/goshorten/backend/shortener"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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

// TestInvitationTokenStoredHashed verifies the plaintext invite token never
// reaches the database, that the link still works, and that resending
// invalidates the previous link.
func TestInvitationTokenStoredHashed(t *testing.T) {
	pgStore, authStore, pool := setup(t)
	defer pgStore.Pool.Close()
	ctx := context.Background()

	owner := makeUser(t, authStore, "hash-owner")
	ws := *owner.DefaultWorkspaceID
	email := fmt.Sprintf("hash-invitee-%d@example.com", time.Now().UnixNano())

	inv, err := authStore.CreateInvitation(ctx, ws, email, auth.RoleMember, owner.ID)
	if err != nil {
		t.Fatalf("create invitation: %v", err)
	}
	if inv.Token == "" {
		t.Fatal("create should return the plaintext token once")
	}

	var stored string
	if err := pool.QueryRow(ctx, `SELECT token_hash FROM invitations WHERE id = $1`, inv.ID).Scan(&stored); err != nil {
		t.Fatalf("read token_hash: %v", err)
	}
	if stored == inv.Token || stored != auth.HashInviteToken(inv.Token) {
		t.Fatalf("stored token_hash %q is not the SHA-256 of the token", stored)
	}

	if _, err := authStore.GetInvitationByToken(ctx, inv.Token); err != nil {
		t.Fatalf("lookup by plaintext token: %v", err)
	}
	if _, err := authStore.GetInvitationByToken(ctx, stored); err == nil {
		t.Fatal("lookup by the stored hash must not succeed")
	}

	// Listing never exposes a token.
	list, err := authStore.ListInvitations(ctx, ws, true)
	if err != nil {
		t.Fatalf("list invitations: %v", err)
	}
	for _, l := range list {
		if l.Token != "" {
			t.Fatal("ListInvitations returned a token")
		}
	}

	// Resend rotates the token; the old link stops working.
	resent, err := authStore.ResendInvitation(ctx, ws, inv.ID)
	if err != nil {
		t.Fatalf("resend: %v", err)
	}
	if resent.Token == "" || resent.Token == inv.Token {
		t.Fatal("resend should return a fresh plaintext token")
	}
	if _, err := authStore.GetInvitationByToken(ctx, inv.Token); err == nil {
		t.Fatal("old token still valid after resend")
	}
	if _, err := authStore.GetInvitationByToken(ctx, resent.Token); err != nil {
		t.Fatalf("new token rejected: %v", err)
	}
}

// TestLoginRateLimit verifies failed logins are throttled per account, that the
// refusal maps to ResourceExhausted, and that a disabled account is only
// reported after the correct password.
func TestLoginRateLimit(t *testing.T) {
	pgStore, authStore, _ := setup(t)
	defer pgStore.Pool.Close()
	ctx := context.Background()

	email := fmt.Sprintf("ratelimit-%d@example.com", time.Now().UnixNano())
	hash, err := auth.HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	u, err := authStore.CreateUser(ctx, email, "RL", "user", &hash, nil, nil)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	srv := &shortener.AuthServer{
		AuthStore: authStore,
		JWTMgr:    auth.NewJWTManager("test-secret", 1),
		LoginLimiter: &ratelimit.LoginLimiter{
			Store: ratelimit.NewMemoryStore(), MaxPerIP: 100, MaxPerAccount: 3, Window: time.Minute,
		},
	}
	login := func(pw string) error {
		_, err := srv.Login(ctx, &pb.LoginRequest{Email: email, Password: pw})
		return err
	}

	for i := 0; i < 3; i++ {
		if code := status.Code(login("wrong")); code != codes.Unauthenticated {
			t.Fatalf("attempt %d: code %v, want Unauthenticated", i, code)
		}
	}
	// Locked now, even with the right password.
	if code := status.Code(login("correct horse")); code != codes.ResourceExhausted {
		t.Fatalf("after 3 failures: code %v, want ResourceExhausted", code)
	}

	// Unknown accounts are throttled too and give the same error as a bad password.
	ghost := fmt.Sprintf("ghost-%d@example.com", time.Now().UnixNano())
	if _, err := srv.Login(ctx, &pb.LoginRequest{Email: ghost, Password: "x"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unknown account: %v, want Unauthenticated", err)
	}

	// Fresh limiter: disabled account is revealed only with the right password.
	srv.LoginLimiter = &ratelimit.LoginLimiter{Store: ratelimit.NewMemoryStore(), MaxPerIP: 100, MaxPerAccount: 3, Window: time.Minute}
	inactive := false
	if _, err := authStore.UpdateUser(ctx, u.ID, auth.UpdateUserParams{IsActive: &inactive}); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	if code := status.Code(login("wrong")); code != codes.Unauthenticated {
		t.Fatalf("disabled + wrong password: code %v, want Unauthenticated", code)
	}
	if code := status.Code(login("correct horse")); code != codes.PermissionDenied {
		t.Fatalf("disabled + right password: code %v, want PermissionDenied", code)
	}
}
