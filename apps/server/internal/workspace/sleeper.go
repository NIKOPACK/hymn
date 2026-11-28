package workspace

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrMemoryBudgetExceeded indicates the host workspace memory budget cannot accommodate the requested workspace.
var ErrMemoryBudgetExceeded = errors.New("workspace: host memory budget exceeded")

// RunningWorkspace describes a running workspace row tracked by the sleep manager.
type RunningWorkspace struct {
	ID                    string
	TeamID                string
	ExternalWorkspaceID   string
	HarnessURL            string
	CredentialMountPolicy string
	DirectLoginAllowed    bool
	MemoryMB              int32
}

// SleepStore defines persistence queries required by SleepManager.
type SleepStore interface {
	SumRunningWorkspaceMemoryMB(ctx context.Context) (int64, error)
	ListRunningWorkspacesLRU(ctx context.Context) ([]RunningWorkspace, error)
	ListIdleRunningWorkspaces(ctx context.Context, cutoff time.Time) ([]RunningWorkspace, error)
	MarkWorkspaceSleeping(ctx context.Context, teamID, workspaceID string) error
}

// SleepManager enforces host memory budgets via LRU eviction and sweeps idle running workspaces.
type SleepManager struct {
	store            SleepStore
	adapter          Adapter
	maxTotalMemoryMB int32
}

// NewSleepManager constructs a SleepManager with a positive host memory ceiling.
func NewSleepManager(store SleepStore, adapter Adapter, maxTotalMemoryMB int32) *SleepManager {
	if maxTotalMemoryMB <= 0 {
		maxTotalMemoryMB = 6144
	}
	return &SleepManager{
		store:            store,
		adapter:          adapter,
		maxTotalMemoryMB: maxTotalMemoryMB,
	}
}

// EnsureMemoryBudget sleeps least-recently-used running workspaces until additionalMemoryMB fits within budget.
func (m *SleepManager) EnsureMemoryBudget(ctx context.Context, additionalMemoryMB int32, excludeWorkspaceID string) ([]string, error) {
	if m.store == nil || m.adapter == nil {
		return nil, ErrWorkspaceBackendUnavailable
	}
	if int64(additionalMemoryMB) > int64(m.maxTotalMemoryMB) {
		return nil, fmt.Errorf("%w: requested %d MB exceeds host limit %d MB", ErrMemoryBudgetExceeded, additionalMemoryMB, m.maxTotalMemoryMB)
	}

	usedMB, err := m.store.SumRunningWorkspaceMemoryMB(ctx)
	if err != nil {
		return nil, err
	}

	budget := int64(m.maxTotalMemoryMB)
	if usedMB+int64(additionalMemoryMB) <= budget {
		return []string{}, nil
	}

	lruList, err := m.store.ListRunningWorkspacesLRU(ctx)
	if err != nil {
		return nil, err
	}

	sleptIDs := make([]string, 0)
	for _, candidate := range lruList {
		if usedMB+int64(additionalMemoryMB) <= budget {
			break
		}
		if candidate.ID == excludeWorkspaceID {
			continue
		}
		if err := m.adapter.Sleep(ctx, candidate.ExternalWorkspaceID); err != nil {
			return sleptIDs, err
		}
		if err := m.store.MarkWorkspaceSleeping(ctx, candidate.TeamID, candidate.ID); err != nil {
			return sleptIDs, err
		}
		usedMB -= int64(candidate.MemoryMB)
		if usedMB < 0 {
			usedMB = 0
		}
		sleptIDs = append(sleptIDs, candidate.ID)
	}

	if usedMB+int64(additionalMemoryMB) > budget {
		return sleptIDs, fmt.Errorf("%w: insufficient reclaimable memory", ErrMemoryBudgetExceeded)
	}
	return sleptIDs, nil
}

// SleepIdleWorkspaces puts all running workspaces past their idle timeout to sleep.
func (m *SleepManager) SleepIdleWorkspaces(ctx context.Context, now time.Time) ([]string, error) {
	if m.store == nil || m.adapter == nil {
		return nil, ErrWorkspaceBackendUnavailable
	}

	idle, err := m.store.ListIdleRunningWorkspaces(ctx, now.UTC())
	if err != nil {
		return nil, err
	}

	sleptIDs := make([]string, 0, len(idle))
	for _, ws := range idle {
		if err := m.adapter.Sleep(ctx, ws.ExternalWorkspaceID); err != nil {
			return sleptIDs, err
		}
		if err := m.store.MarkWorkspaceSleeping(ctx, ws.TeamID, ws.ID); err != nil {
			return sleptIDs, err
		}
		sleptIDs = append(sleptIDs, ws.ID)
	}
	return sleptIDs, nil
}
