package store

import (
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestUsersAdminBootstrap(t *testing.T) {
	st, err := Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u, err := st.UserByUsername("admin")
	if err != nil || u == nil {
		t.Fatalf("admin: %v %v", u, err)
	}
	if u.Role != UserRoleAdmin || u.Status != UserStatusActive {
		t.Fatalf("role/status: %+v", u)
	}
}

func TestUserRegisterApprove(t *testing.T) {
	st, err := Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	if err := st.CreateUser("alice", string(hash), UserRoleUser, UserStatusPending); err != nil {
		t.Fatal(err)
	}
	pending, err := st.ListPendingUsers()
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending: %v %v", pending, err)
	}
	if err := st.ApproveUser(pending[0].ID); err != nil {
		t.Fatal(err)
	}
	u, err := st.UserByUsername("alice")
	if err != nil || u == nil || u.Status != UserStatusActive {
		t.Fatalf("approved: %+v %v", u, err)
	}
}

func TestSession(t *testing.T) {
	st, err := Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	admin, _ := st.UserByUsername("admin")
	exp := time.Now().Add(time.Hour)
	if err := st.CreateSession(admin.ID, "tok123", exp); err != nil {
		t.Fatal(err)
	}
	u, err := st.UserBySession("tok123")
	if err != nil || u == nil || u.Username != "admin" {
		t.Fatalf("session: %+v %v", u, err)
	}
}
