// Package acl implements Hymn's fail-closed authorization engine.
package acl

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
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

// Permission represents one of the 5 explicit ACL permission states.
type Permission string

// Supported explicit ACL permission states.
const (
	PermissionDeny    Permission = "deny"
	PermissionRead    Permission = "read"
	PermissionUse     Permission = "use"
	PermissionApprove Permission = "approve"
	PermissionManage  Permission = "manage"
)

// ValidPermission reports whether p is a recognized ACL permission state.
func ValidPermission(p Permission) bool {
	switch p {
	case PermissionDeny, PermissionRead, PermissionUse, PermissionApprove, PermissionManage:
		return true
	default:
		return false
	}
}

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
	ReasonAllowedTree        ReasonCode = "ALLOWED_TREE"
	ReasonApprovalRequired   ReasonCode = "APPROVAL_REQUIRED"
	ReasonACLDenied          ReasonCode = "ACL_DENIED"
	ReasonSourceUnavailable  ReasonCode = "SOURCE_UNAVAILABLE"
)

// SourceType identifies how an effective permission was resolved.
type SourceType string

// Provenance sources returned by Engine.Explain.
const (
	SourceOwner          SourceType = "owner"
	SourceMemberOverride SourceType = "member_override"
	SourceRoleUnion      SourceType = "role_union"
	SourceDefaultDeny    SourceType = "default_deny"
	SourceEgalitarian    SourceType = "egalitarian"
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

// PermissionNode represents a node in a team's permission tree.
type PermissionNode struct {
	ID       string
	ParentID string
	Path     string
	Name     string
	NodeKind string
	IsSystem bool
}

// Role represents a team ACL role.
type Role struct {
	ID   string
	Name string
	Slug string
}

// TeamSnapshot holds a point-in-time ACL snapshot for a single team space.
type TeamSnapshot struct {
	ACLMode       string
	Members       map[string]Member
	NodesByPath   map[string]PermissionNode
	RolesByID     map[string]Role
	MemberRoles   map[string][]string
	RoleEntries   map[string]Permission // key: nodeID + ":" + roleID
	MemberEntries map[string]Permission // key: nodeID + ":" + memberID
}

// EffectivePermission describes the resolved permission and provenance chain for a member on a node.
type EffectivePermission struct {
	NodePath        string
	Permission      Permission
	SourceType      SourceType
	SourceNodePath  string
	SourceRoleNames []string
	Inherited       bool
}

// ErrNotFound indicates a team or member does not exist in the directory.
var ErrNotFound = errors.New("acl: not found")

// Directory provides member, ACL mode, and team snapshot lookups for a team.
type Directory interface {
	GetMember(ctx context.Context, teamID, memberID string) (Member, error)
	GetACLMode(ctx context.Context, teamID string) (string, error)
	GetTeamSnapshot(ctx context.Context, teamID string) (TeamSnapshot, error)
}

// Engine checks and explains whether a team member may perform an action on a node.
type Engine interface {
	Check(ctx context.Context, teamID, memberID string, node Node, action Action) (Decision, error)
	Explain(ctx context.Context, teamID, memberID, nodePath string) (EffectivePermission, error)
	InvalidateTeam(teamID string)
}

const defaultCacheTTL = 3 * time.Second

type cachedSnapshot struct {
	snapshot  TeamSnapshot
	expiresAt time.Time
}

type engine struct {
	dir   Directory
	ttl   time.Duration
	now   func() time.Time
	mu    sync.RWMutex
	cache map[string]cachedSnapshot
}

// NewEngine constructs the fail-closed Hymn ACL engine (supporting both egalitarian and tree_acl modes).
func NewEngine(d Directory) Engine {
	return NewEngineWithClock(d, defaultCacheTTL, time.Now)
}

// NewEgalitarianEngine constructs the Hymn ACL engine (kept as an alias for v0.1 callers).
func NewEgalitarianEngine(d Directory) Engine {
	return NewEngine(d)
}

// NewEngineWithClock constructs an ACL engine with a custom cache TTL and clock (primarily for testing).
func NewEngineWithClock(d Directory, ttl time.Duration, nowFn func() time.Time) Engine {
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &engine{
		dir:   d,
		ttl:   ttl,
		now:   nowFn,
		cache: make(map[string]cachedSnapshot),
	}
}

func (e *engine) InvalidateTeam(teamID string) {
	if teamID == "" {
		return
	}
	e.mu.Lock()
	delete(e.cache, teamID)
	e.mu.Unlock()
}

func (e *engine) loadSnapshot(ctx context.Context, teamID string) (TeamSnapshot, error) {
	if e.dir == nil {
		return TeamSnapshot{}, fmt.Errorf("acl directory is nil")
	}
	if strings.TrimSpace(teamID) == "" {
		return TeamSnapshot{}, ErrNotFound
	}

	now := e.now()
	e.mu.RLock()
	entry, ok := e.cache[teamID]
	e.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.snapshot, nil
	}

	snap, err := e.dir.GetTeamSnapshot(ctx, teamID)
	if err != nil {
		return TeamSnapshot{}, err
	}

	e.mu.Lock()
	e.cache[teamID] = cachedSnapshot{
		snapshot:  snap,
		expiresAt: e.now().Add(e.ttl),
	}
	e.mu.Unlock()
	return snap, nil
}

func (e *engine) Check(ctx context.Context, teamID, memberID string, node Node, action Action) (Decision, error) {
	snap, err := e.loadSnapshot(ctx, teamID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Decision{Allowed: false, Reason: ReasonACLDenied}, nil
		}
		return Decision{Allowed: false, Reason: ReasonSourceUnavailable}, fmt.Errorf("load acl snapshot: %w", err)
	}

	member, ok := snap.Members[memberID]
	if !ok || member.TeamID != teamID {
		return Decision{Allowed: false, Reason: ReasonACLDenied}, nil
	}

	switch snap.ACLMode {
	case "egalitarian":
		return checkEgalitarian(member, node.Path, action), nil
	case "tree_acl":
		eff := evaluateTreeACL(snap, teamID, member, node.Path)
		return decisionForEffective(eff, member, action), nil
	default:
		return Decision{Allowed: false, Reason: ReasonACLDenied}, nil
	}
}

func (e *engine) Explain(ctx context.Context, teamID, memberID, nodePath string) (EffectivePermission, error) {
	cleanTarget := cleanNodePath(nodePath)
	snap, err := e.loadSnapshot(ctx, teamID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return EffectivePermission{
				NodePath:        cleanTarget,
				Permission:      PermissionDeny,
				SourceType:      SourceDefaultDeny,
				SourceRoleNames: []string{},
			}, nil
		}
		return EffectivePermission{}, fmt.Errorf("load acl snapshot: %w", err)
	}

	member, ok := snap.Members[memberID]
	if !ok || member.TeamID != teamID {
		return EffectivePermission{
			NodePath:        cleanTarget,
			Permission:      PermissionDeny,
			SourceType:      SourceDefaultDeny,
			SourceRoleNames: []string{},
		}, nil
	}

	switch snap.ACLMode {
	case "egalitarian":
		return explainEgalitarian(member, cleanTarget), nil
	case "tree_acl":
		return evaluateTreeACL(snap, teamID, member, cleanTarget), nil
	default:
		return EffectivePermission{
			NodePath:        cleanTarget,
			Permission:      PermissionDeny,
			SourceType:      SourceDefaultDeny,
			SourceRoleNames: []string{},
		}, nil
	}
}

func checkEgalitarian(member Member, nodePath string, action Action) Decision {
	cleanTarget := cleanNodePath(nodePath)
	if isGovernanceNode(cleanTarget) && action == ActionManage {
		if member.MemberType == "human" && member.IsOwner {
			return Decision{Allowed: true, Reason: ReasonAllowedOwner}
		}
		return Decision{Allowed: false, Reason: ReasonACLDenied}
	}

	if member.MemberType == "bot" && isProdResourceNode(cleanTarget) && action != ActionView {
		return Decision{Allowed: false, Reason: ReasonACLDenied}
	}

	return Decision{Allowed: true, Reason: ReasonAllowedEgalitarian}
}

func explainEgalitarian(member Member, nodePath string) EffectivePermission {
	if member.MemberType == "human" && member.IsOwner {
		return EffectivePermission{
			NodePath:        nodePath,
			Permission:      PermissionManage,
			SourceType:      SourceOwner,
			SourceNodePath:  "/team",
			SourceRoleNames: []string{},
			Inherited:       nodePath != "/team",
		}
	}
	if isGovernanceNode(nodePath) {
		return EffectivePermission{
			NodePath:        nodePath,
			Permission:      PermissionRead,
			SourceType:      SourceEgalitarian,
			SourceNodePath:  "/team",
			SourceRoleNames: []string{},
			Inherited:       nodePath != "/team",
		}
	}
	if member.MemberType == "bot" && isProdResourceNode(nodePath) {
		return EffectivePermission{
			NodePath:        nodePath,
			Permission:      PermissionRead,
			SourceType:      SourceEgalitarian,
			SourceNodePath:  "/team",
			SourceRoleNames: []string{},
			Inherited:       nodePath != "/team",
		}
	}
	return EffectivePermission{
		NodePath:        nodePath,
		Permission:      PermissionUse,
		SourceType:      SourceEgalitarian,
		SourceNodePath:  "/team",
		SourceRoleNames: []string{},
		Inherited:       nodePath != "/team",
	}
}

func evaluateTreeACL(snap TeamSnapshot, teamID string, member Member, rawPath string) EffectivePermission {
	cleanTarget := resolveCanonicalTreePath(snap, rawPath)
	if member.TeamID != teamID {
		return EffectivePermission{
			NodePath:        cleanTarget,
			Permission:      PermissionDeny,
			SourceType:      SourceDefaultDeny,
			SourceRoleNames: []string{},
		}
	}

	if member.MemberType == "human" && member.IsOwner {
		return EffectivePermission{
			NodePath:        cleanTarget,
			Permission:      PermissionManage,
			SourceType:      SourceOwner,
			SourceNodePath:  "/team",
			SourceRoleNames: []string{},
			Inherited:       cleanTarget != "/team",
		}
	}

	ancestors := ancestorPaths(snap, cleanTarget)

	// Step 3: Member personal override (bottom-up nearest node wins immediately).
	for _, anc := range ancestors {
		n, ok := snap.NodesByPath[anc]
		if !ok {
			continue
		}
		if perm, found := snap.MemberEntries[n.ID+":"+member.ID]; found {
			return EffectivePermission{
				NodePath:        cleanTarget,
				Permission:      perm,
				SourceType:      SourceMemberOverride,
				SourceNodePath:  anc,
				SourceRoleNames: []string{},
				Inherited:       anc != cleanTarget,
			}
		}
	}

	// Step 4: Multi-role union (explicit deny wins; else highest allow rank).
	roleIDs := snap.MemberRoles[member.ID]
	var denyRoles []string
	var denyNodePath string

	bestRank := 0
	bestPerm := PermissionDeny
	bestNodePath := ""
	var bestRoles []string

	for _, roleID := range roleIDs {
		roleName := roleID
		if r, ok := snap.RolesByID[roleID]; ok && r.Name != "" {
			roleName = r.Name
		}

		resolved := false
		var resolvedPerm Permission
		var resolvedPath string
		for _, anc := range ancestors {
			n, ok := snap.NodesByPath[anc]
			if !ok {
				continue
			}
			if perm, found := snap.RoleEntries[n.ID+":"+roleID]; found {
				resolved = true
				resolvedPerm = perm
				resolvedPath = anc
				break
			}
		}
		if !resolved {
			continue
		}

		if resolvedPerm == PermissionDeny {
			denyRoles = append(denyRoles, roleName)
			if denyNodePath == "" || len(resolvedPath) > len(denyNodePath) {
				denyNodePath = resolvedPath
			}
			continue
		}

		rank := allowRank(resolvedPerm)
		if rank > bestRank {
			bestRank = rank
			bestPerm = resolvedPerm
			bestNodePath = resolvedPath
			bestRoles = []string{roleName}
		} else if rank == bestRank && rank > 0 {
			bestRoles = append(bestRoles, roleName)
			if len(resolvedPath) > len(bestNodePath) {
				bestNodePath = resolvedPath
			}
		}
	}

	if len(denyRoles) > 0 {
		slices.Sort(denyRoles)
		return EffectivePermission{
			NodePath:        cleanTarget,
			Permission:      PermissionDeny,
			SourceType:      SourceRoleUnion,
			SourceNodePath:  denyNodePath,
			SourceRoleNames: denyRoles,
			Inherited:       denyNodePath != cleanTarget,
		}
	}

	if bestRank > 0 {
		slices.Sort(bestRoles)
		return EffectivePermission{
			NodePath:        cleanTarget,
			Permission:      bestPerm,
			SourceType:      SourceRoleUnion,
			SourceNodePath:  bestNodePath,
			SourceRoleNames: bestRoles,
			Inherited:       bestNodePath != cleanTarget,
		}
	}

	// Step 5: Fail-closed default deny.
	return EffectivePermission{
		NodePath:        cleanTarget,
		Permission:      PermissionDeny,
		SourceType:      SourceDefaultDeny,
		SourceRoleNames: []string{},
	}
}

func decisionForEffective(eff EffectivePermission, member Member, action Action) Decision {
	switch eff.Permission {
	case PermissionManage:
		switch action {
		case ActionView, ActionUse, ActionWrite, ActionApprove, ActionManage:
			if eff.SourceType == SourceOwner && member.MemberType == "human" && member.IsOwner {
				return Decision{Allowed: true, Reason: ReasonAllowedOwner}
			}
			return Decision{Allowed: true, Reason: ReasonAllowedTree}
		default:
			return Decision{Allowed: false, Reason: ReasonACLDenied}
		}
	case PermissionUse:
		switch action {
		case ActionView, ActionUse, ActionWrite:
			return Decision{Allowed: true, Reason: ReasonAllowedTree}
		default:
			return Decision{Allowed: false, Reason: ReasonACLDenied}
		}
	case PermissionApprove:
		switch action {
		case ActionView:
			return Decision{Allowed: true, Reason: ReasonAllowedTree}
		case ActionUse, ActionWrite, ActionApprove:
			return Decision{Allowed: false, Reason: ReasonApprovalRequired}
		default:
			return Decision{Allowed: false, Reason: ReasonACLDenied}
		}
	case PermissionRead:
		if action == ActionView {
			return Decision{Allowed: true, Reason: ReasonAllowedTree}
		}
		return Decision{Allowed: false, Reason: ReasonACLDenied}
	default:
		return Decision{Allowed: false, Reason: ReasonACLDenied}
	}
}

func allowRank(p Permission) int {
	switch p {
	case PermissionRead:
		return 1
	case PermissionApprove:
		return 2
	case PermissionUse:
		return 3
	case PermissionManage:
		return 4
	default:
		return 0
	}
}

func cleanNodePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "/team"
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." {
		return "/team"
	}
	return cleaned
}

func resolveCanonicalTreePath(snap TeamSnapshot, raw string) string {
	cleaned := cleanNodePath(raw)
	if _, ok := snap.NodesByPath[cleaned]; ok {
		return cleaned
	}
	for _, legacy := range []string{"/team/arena", "/team/repos", "/team/tasks"} {
		if cleaned == legacy || strings.HasPrefix(cleaned, legacy+"/") {
			return "/team/code" + strings.TrimPrefix(cleaned, "/team")
		}
	}
	return cleaned
}

func ancestorPaths(snap TeamSnapshot, cleanTarget string) []string {
	var out []string
	cur := cleanTarget
	for {
		out = append(out, cur)
		if cur == "/team" || cur == "/" {
			break
		}
		parent := path.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if cur == "/team" {
		if _, hasSlashRoot := snap.NodesByPath["/"]; hasSlashRoot {
			out = append(out, "/")
		}
	}
	return out
}

func isGovernanceNode(nodePath string) bool {
	trimmed := strings.TrimSpace(nodePath)
	return trimmed == "/team/governance" || strings.HasPrefix(trimmed, "/team/governance/")
}

func isProdResourceNode(nodePath string) bool {
	trimmed := strings.TrimSpace(nodePath)
	return trimmed == "/team/resources/prod" || strings.HasPrefix(trimmed, "/team/resources/prod/")
}
