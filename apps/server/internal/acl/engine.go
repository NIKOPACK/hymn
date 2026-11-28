// Package acl implements Hymn's fail-closed authorization engine.
package acl

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Action represents an authorization action on a resource node.
type Action string

// Supported authorization actions on a resource node.
const (
	ActionView    Action = "view"
	ActionUse     Action = "use"
	ActionWrite   Action = "write"
	ActionApprove Action = "approve"
	ActionManage  Action = "manage"
)

// Node identifies a target node in the team resource tree.
type Node struct {
	Path string
}

// ReasonCode explains why an authorization check was allowed or denied.
type ReasonCode string

// Reason codes returned by Engine.Check.
const (
	ReasonAllowedEgalitarian ReasonCode = "ALLOWED_EGALITARIAN"
	ReasonAllowedOwner       ReasonCode = "ALLOWED_OWNER"
	ReasonACLDenied          ReasonCode = "ACL_DENIED"
	ReasonSourceUnavailable  ReasonCode = "SOURCE_UNAVAILABLE"
)

// Decision holds the authorization outcome and reason code.
type Decision struct {
	Allowed bool
	Reason  ReasonCode
}

// Member represents a team member subject for authorization checks.
type Member struct {
	ID         string
	TeamID     string
	MemberType string
	IsOwner    bool
}

var (
	// ErrNotFound indicates a team or member does not exist in the directory.
	ErrNotFound = errors.New("acl: not found")
	// ErrTreeACLNotImplemented indicates tree_acl mode is not yet implemented in v0.1.
	ErrTreeACLNotImplemented = errors.New("acl: tree_acl mode is not implemented in v0.1")
)

// Directory provides member and ACL mode lookups for a team.
type Directory interface {
	GetMember(ctx context.Context, teamID, memberID string) (Member, error)
	GetACLMode(ctx context.Context, teamID string) (string, error)
}

// Engine checks whether a team member may perform an action on a node.
type Engine interface {
	Check(ctx context.Context, teamID, memberID string, node Node, action Action) (Decision, error)
}

type egalitarianEngine struct {
	dir Directory
}

// NewEgalitarianEngine constructs the v0.1 fail-closed egalitarian ACL engine.
func NewEgalitarianEngine(d Directory) Engine {
	return &egalitarianEngine{dir: d}
}

func (e *egalitarianEngine) Check(ctx context.Context, teamID, memberID string, node Node, action Action) (Decision, error) {
	if e.dir == nil {
		return Decision{Allowed: false, Reason: ReasonSourceUnavailable}, fmt.Errorf("acl directory is nil")
	}

	aclMode, err := e.dir.GetACLMode(ctx, teamID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Decision{Allowed: false, Reason: ReasonACLDenied}, nil
		}
		return Decision{Allowed: false, Reason: ReasonSourceUnavailable}, fmt.Errorf("get acl mode: %w", err)
	}

	if aclMode == "tree_acl" {
		return Decision{Allowed: false, Reason: ReasonACLDenied}, ErrTreeACLNotImplemented
	}

	if aclMode != "egalitarian" {
		return Decision{Allowed: false, Reason: ReasonACLDenied}, nil
	}

	member, err := e.dir.GetMember(ctx, teamID, memberID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Decision{Allowed: false, Reason: ReasonACLDenied}, nil
		}
		return Decision{Allowed: false, Reason: ReasonSourceUnavailable}, fmt.Errorf("get member: %w", err)
	}

	if member.TeamID != teamID {
		return Decision{Allowed: false, Reason: ReasonACLDenied}, nil
	}

	if isGovernanceNode(node.Path) && action == ActionManage {
		if member.MemberType == "human" && member.IsOwner {
			return Decision{Allowed: true, Reason: ReasonAllowedOwner}, nil
		}
		return Decision{Allowed: false, Reason: ReasonACLDenied}, nil
	}

	return Decision{Allowed: true, Reason: ReasonAllowedEgalitarian}, nil
}

func isGovernanceNode(path string) bool {
	trimmed := strings.TrimSpace(path)
	return trimmed == "/team/governance" || strings.HasPrefix(trimmed, "/team/governance/")
}
