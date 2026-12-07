package security_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := security.HashPassword("Str0ngPass!23")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	ok, err := security.VerifyPassword("Str0ngPass!23", hash)
	if err != nil || !ok {
		t.Fatalf("expected valid password to verify, ok=%v err=%v", ok, err)
	}
	ok, err = security.VerifyPassword("WrongPass!23", hash)
	if err != nil || ok {
		t.Fatalf("expected wrong password to fail, ok=%v err=%v", ok, err)
	}
}

func TestJWTIssueAndVerify(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	mgr, err := security.NewJWTManager(key, "orbit-hr-api", "orbit-hr-clients", 5*time.Minute)
	if err != nil {
		t.Fatalf("new jwt manager: %v", err)
	}

	uid := uuid.New()
	tok, _, err := mgr.Issue(uid, true)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	claims, err := mgr.Verify(tok)
	if err != nil {
		t.Fatalf("verify token: %v", err)
	}
	if claims.UserID != uid || !claims.IsPlatformOperator {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	if _, err := mgr.Verify(tok + "tampered"); err == nil {
		t.Fatalf("expected tampered token to fail")
	}

	otherMgr, _ := security.NewJWTManager([]byte("fedcba9876543210fedcba9876543210"), "orbit-hr-api", "orbit-hr-clients", 5*time.Minute)
	if _, err := otherMgr.Verify(tok); err == nil {
		t.Fatalf("expected wrong key to fail verification")
	}
}
