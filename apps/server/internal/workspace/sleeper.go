package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

// EvictedWorkspace identifies a workspace slept by LRU budget enforcement along with its owning team.
type EvictedWorkspace struct {
	ID     string
	TeamID string
}

// EnsureMemoryBudget sleeps least-recently-used running workspaces until additionalMemoryMB fits within budget.
// It pre-plans evictions before sleeping any workspace so insufficient reclaimable memory leaves running workspaces untouched.
func (m *SleepManager) EnsureMemoryBudget(ctx context.Context, additionalMemoryMB int32, excludeWorkspaceID string) ([]EvictedWorkspace, error) {
	if m.store == nil || m.adapter == nil {
		return nil, ErrWorkspaceBackendUnavailable
	}
	if additionalMemoryMB <= 0 {
		return []EvictedWorkspace{}, nil
	}
	budget := int64(m.maxTotalMemoryMB)
	if int64(additionalMemoryMB) > budget {
		return nil, fmt.Errorf("%w: requested %d MB exceeds host limit %d MB", ErrMemoryBudgetExceeded, additionalMemoryMB, m.maxTotalMemoryMB)
	}

	usedMB, err := m.store.SumRunningWorkspaceMemoryMB(ctx)
	if err != nil {
		return nil, err
	}
	if usedMB+int64(additionalMemoryMB) <= budget {
		return []EvictedWorkspace{}, nil
	}

	lruList, err := m.store.ListRunningWorkspacesLRU(ctx)
	if err != nil {
		return nil, err
	}

	simulatedUsed := usedMB
	planned := make([]RunningWorkspace, 0)
	for _, candidate := range lruList {
		if simulatedUsed+int64(additionalMemoryMB) <= budget {
			break
		}
		if candidate.ID == excludeWorkspaceID {
			continue
		}
		planned = append(planned, candidate)
		simulatedUsed -= int64(candidate.MemoryMB)
		if simulatedUsed < 0 {
			simulatedUsed = 0
		}
	}

	if simulatedUsed+int64(additionalMemoryMB) > budget {
		return nil, fmt.Errorf("%w: insufficient reclaimable memory", ErrMemoryBudgetExceeded)
	}

	slept := make([]EvictedWorkspace, 0, len(planned))
	for _, candidate := range planned {
		if strings.TrimSpace(candidate.ExternalWorkspaceID) != "" {
			if err := m.adapter.Sleep(ctx, candidate.ExternalWorkspaceID); err != nil {
				return slept, err
			}
		}
		if err := m.store.MarkWorkspaceSleeping(ctx, candidate.TeamID, candidate.ID); err != nil {
			return slept, err
		}
		slept = append(slept, EvictedWorkspace{
			ID:     candidate.ID,
			TeamID: candidate.TeamID,
		})
	}
	return slept, nil
}

// SleepIdleWorkspaces puts all running workspaces past their idle timeout to sleep, continuing past single-workspace errors.
func (m *SleepManager) SleepIdleWorkspaces(ctx context.Context, now time.Time) ([]string, error) {
	if m.store == nil || m.adapter == nil {
		return nil, ErrWorkspaceBackendUnavailable
	}

	idle, err := m.store.ListIdleRunningWorkspaces(ctx, now.UTC())
	if err != nil {
		return nil, err
	}

	sleptIDs := make([]string, 0, len(idle))
	var errs []error
	for _, ws := range idle {
		if strings.TrimSpace(ws.ExternalWorkspaceID) != "" {
			if sleepErr := m.adapter.Sleep(ctx, ws.ExternalWorkspaceID); sleepErr != nil {
				errs = append(errs, fmt.Errorf("sleep workspace %s: %w", ws.ID, sleepErr))
				continue
			}
		}
		if markErr := m.store.MarkWorkspaceSleeping(ctx, ws.TeamID, ws.ID); markErr != nil {
			errs = append(errs, fmt.Errorf("mark sleeping %s: %w", ws.ID, markErr))
			continue
		}
		sleptIDs = append(sleptIDs, ws.ID)
	}
	return sleptIDs, errors.Join(errs...)
}
