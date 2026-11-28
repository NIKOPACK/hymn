import { useEffect, useRef, useState } from "react";
import type { Team } from "../../api/types.ts";
import { ChevronDownIcon, LinkIcon, PlusIcon } from "../../shared/ui/Icons.tsx";

interface TeamSwitcherProps {
  teams: Team[];
  activeTeam: Team;
  onSelectTeam: (teamId: string) => void;
  onOpenCreateTeam: () => void;
  onOpenJoinTeam: () => void;
}

export function TeamSwitcher({
  teams,
  activeTeam,
  onSelectTeam,
  onOpenCreateTeam,
  onOpenJoinTeam,
}: TeamSwitcherProps) {
  const [open, setOpen] = useState(false);
  const containerRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) {
      return;
    }
    const handleOutside = (event: MouseEvent) => {
      if (
        containerRef.current !== null &&
        event.target instanceof Node &&
        !containerRef.current.contains(event.target)
      ) {
        setOpen(false);
      }
    };
    window.addEventListener("mousedown", handleOutside);
    return () => {
      window.removeEventListener("mousedown", handleOutside);
    };
  }, [open]);

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={`Active team ${activeTeam.name}`}
        onClick={() => {
          setOpen((prev) => !prev);
        }}
        className="inline-flex items-center gap-2 border border-zinc-800 bg-zinc-900/50 px-2.5 py-1 text-[13px] text-zinc-100 transition-colors hover:border-zinc-700 hover:bg-zinc-900"
      >
        <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
        <span className="font-medium">{activeTeam.name}</span>
        <span className="font-mono text-xs text-zinc-500">
          {activeTeam.gitProvider} · {activeTeam.modelAuthMode}
        </span>
        <ChevronDownIcon className="h-3.5 w-3.5 text-zinc-400" />
      </button>

      {open && (
        <div
          role="listbox"
          aria-label="Team spaces"
          className="absolute left-0 z-40 mt-1.5 w-72 border border-zinc-800 bg-zinc-950 py-1"
        >
          <div className="px-2.5 py-1 text-xs text-zinc-500">
            Team spaces ({String(teams.length)})
          </div>

          <div className="max-h-56 overflow-y-auto">
            {teams.map((t) => {
              const selected = t.id === activeTeam.id;
              return (
                <button
                  key={t.id}
                  type="button"
                  role="option"
                  aria-selected={selected}
                  onClick={() => {
                    setOpen(false);
                    onSelectTeam(t.id);
                  }}
                  className={`flex w-full items-center justify-between px-2.5 py-1.5 text-left text-[13px] transition-colors ${
                    selected
                      ? "bg-zinc-900 text-zinc-50"
                      : "text-zinc-300 hover:bg-zinc-900/60"
                  }`}
                >
                  <span className="flex items-center gap-2 truncate">
                    <span
                      className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                        selected ? "bg-emerald-400" : "bg-zinc-600"
                      }`}
                    />
                    <span className="truncate font-medium">{t.name}</span>
                  </span>
                  <span className="ml-2 shrink-0 font-mono text-xs text-zinc-500">
                    {t.gitProvider} · {t.modelAuthMode}
                  </span>
                </button>
              );
            })}
          </div>

          <div className="mt-1 border-t border-zinc-800/80 pt-1">
            <button
              type="button"
              onClick={() => {
                setOpen(false);
                onOpenCreateTeam();
              }}
              className="flex w-full items-center gap-2 px-2.5 py-1.5 text-left text-xs text-zinc-300 hover:bg-zinc-900/70"
            >
              <PlusIcon className="h-3.5 w-3.5 text-zinc-400" />
              <span>Create team space</span>
            </button>
            <button
              type="button"
              onClick={() => {
                setOpen(false);
                onOpenJoinTeam();
              }}
              className="flex w-full items-center gap-2 px-2.5 py-1.5 text-left text-xs text-zinc-300 hover:bg-zinc-900/70"
            >
              <LinkIcon className="h-3.5 w-3.5 text-zinc-400" />
              <span>Join with invite code</span>
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
