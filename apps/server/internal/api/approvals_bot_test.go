package api

import (
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/store"
)

func TestComputeApprovalCapabilitiesForbidsBotDecisionAndSelfApproval(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	rec := store.ApprovalRequestRecord{
		ID:                 "req-1",
		TeamID:             "team-1",
		PermissionNodePath: "/team/resources/prod/orders-db",
		RequesterMemberID:  "member-bob",
		Status:             "pending",
		ExpiresAt:          now.Add(5 * time.Minute),
	}

	// Bot with manage ACL cannot decide (canDecide must be false).
	botCaller := store.TeamMemberRecord{ID: "member-bot", TeamID: "team-1", MemberType: "bot", IsOwner: false}
	vis, canDecide, canExec := computeApprovalCapabilities(rec, botCaller, true, now)
	if !vis || canDecide || canExec {
		t.Fatalf("bot caller with manage ACL got vis=%v canDecide=%v canExec=%v, want true/false/false", vis, canDecide, canExec)
	}

	// Non-owner requester even with manage ACL cannot self-approve.
	bobCaller := store.TeamMemberRecord{ID: "member-bob", TeamID: "team-1", MemberType: "human", IsOwner: false}
	vis, canDecide, _ = computeApprovalCapabilities(rec, bobCaller, true, now)
	if !vis || canDecide {
		t.Fatalf("non-owner requester got vis=%v canDecide=%v, want true/false", vis, canDecide)
	}

	// Human subtree manager (not requester) CAN decide.
	carolCaller := store.TeamMemberRecord{ID: "member-carol", TeamID: "team-1", MemberType: "human", IsOwner: false}
	vis, canDecide, _ = computeApprovalCapabilities(rec, carolCaller, true, now)
	if !vis || !canDecide {
		t.Fatalf("human manager got vis=%v canDecide=%v, want true/true", vis, canDecide)
	}

	// Unrelated human without manage cannot even see the request.
	daveCaller := store.TeamMemberRecord{ID: "member-dave", TeamID: "team-1", MemberType: "human", IsOwner: false}
	vis, canDecide, canExec = computeApprovalCapabilities(rec, daveCaller, false, now)
	if vis || canDecide || canExec {
		t.Fatalf("unrelated member got vis=%v canDecide=%v canExec=%v, want false/false/false", vis, canDecide, canExec)
	}
}
