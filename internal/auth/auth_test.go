package auth

import (
	"strings"
	"testing"
	"time"
)

func TestHashPasswordRules(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short passwords must be rejected")
	}
	if _, err := HashPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("passwords bcrypt would truncate must be rejected")
	}
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !checkPassword(&h, "correct horse battery") || checkPassword(&h, "correct horse batterx") {
		t.Fatal("password check is wrong")
	}
	if checkPassword(nil, "anything at all") {
		t.Fatal("unknown account must never succeed")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, time.Minute)
	now := time.Unix(1000, 0)
	l.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if !l.Allow("k") {
			t.Fatalf("attempt %d should be allowed", i+1)
		}
	}
	if l.Allow("k") {
		t.Fatal("4th attempt in the window must be refused")
	}
	if !l.Allow("other") {
		t.Fatal("keys are independent")
	}
	now = now.Add(61 * time.Second)
	if !l.Allow("k") {
		t.Fatal("new window must allow again")
	}
}

func TestRolePermissions(t *testing.T) {
	member := &Principal{Role: RoleCustomerMember, OrgKind: "law_firm"}
	reviewer := &Principal{Role: RolePlatformReviewer, OrgKind: "platform"}
	if member.Can(PermReviewWork) || member.Can(PermPlatformReadAll) {
		t.Fatal("customers must not get staff permissions")
	}
	if !reviewer.Can(PermReviewWork) || reviewer.Can(PermDocumentUnlock) {
		t.Fatal("reviewer permissions wrong")
	}
	var nobody *Principal
	if nobody.Can(PermPropertyAdd) || nobody.Require(PermPropertyAdd) == nil {
		t.Fatal("nil principal can do nothing")
	}
}
