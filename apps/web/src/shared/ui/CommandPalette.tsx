import { useMemo, useState } from "react";
import { CloseIcon, CommandIcon } from "./Icons.tsx";

export interface CommandItem {
  id: string;
  label: string;
  hint?: string;
  onSelect: () => void;
}

interface CommandPaletteProps {
  open: boolean;
  items: CommandItem[];
  onClose: () => void;
}

export function CommandPalette({ open, items, onClose }: CommandPaletteProps) {
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);

  const filtered = useMemo(() => {
    const trimmed = query.trim().toLowerCase();
    if (trimmed === "") {
      return items;
    }
    return items.filter((item) => item.label.toLowerCase().includes(trimmed));
  }, [items, query]);

  if (!open) {
    return null;
  }

  const safeIndex =
    filtered.length === 0 ? 0 : Math.min(activeIndex, filtered.length - 1);

  const handleClose = () => {
    setQuery("");
    setActiveIndex(0);
    onClose();
  };

  const runSelected = (index: number) => {
    const selected = filtered[index];
    if (selected === undefined) {
      return;
    }
    setQuery("");
    setActiveIndex(0);
    onClose();
    selected.onSelect();
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Command palette"
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24"
      onClick={handleClose}
    >
      <div
        className="w-full max-w-lg border border-zinc-800 bg-zinc-950 text-zinc-100"
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        <div className="flex items-center gap-2 border-b border-zinc-800/80 px-3 py-2.5">
          <CommandIcon className="h-4 w-4 text-zinc-500" />
          <input
            autoFocus
            type="text"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActiveIndex(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown") {
                e.preventDefault();
                setActiveIndex((prev) =>
                  filtered.length === 0 ? 0 : (prev + 1) % filtered.length,
                );
              } else if (e.key === "ArrowUp") {
                e.preventDefault();
                setActiveIndex((prev) =>
                  filtered.length === 0
                    ? 0
                    : (prev - 1 + filtered.length) % filtered.length,
                );
              } else if (e.key === "Enter") {
                e.preventDefault();
                runSelected(safeIndex);
              }
            }}
            placeholder="Type a command or jump to team..."
            className="w-full bg-transparent text-[13px] text-zinc-100 placeholder:text-zinc-500 focus:outline-none"
          />
          <button
            type="button"
            aria-label="Close command palette"
            onClick={handleClose}
            className="flex h-6 w-6 items-center justify-center text-zinc-500 hover:text-zinc-200"
          >
            <CloseIcon className="h-3.5 w-3.5" />
          </button>
        </div>

        <ul className="max-h-72 overflow-y-auto py-1">
          {filtered.length === 0 ? (
            <li className="px-3 py-4 text-xs text-zinc-500">
              No matching commands
            </li>
          ) : (
            filtered.map((item, idx) => (
              <li key={item.id}>
                <button
                  type="button"
                  onMouseEnter={() => {
                    setActiveIndex(idx);
                  }}
                  onClick={() => {
                    runSelected(idx);
                  }}
                  className={`flex w-full items-center justify-between px-3 py-2 text-left text-[13px] transition-colors ${
                    idx === safeIndex
                      ? "bg-zinc-900 text-zinc-50"
                      : "text-zinc-300 hover:bg-zinc-900/60"
                  }`}
                >
                  <span>{item.label}</span>
                  {item.hint !== undefined && (
                    <span className="font-mono text-xs text-zinc-500">
                      {item.hint}
                    </span>
                  )}
                </button>
              </li>
            ))
          )}
        </ul>
      </div>
    </div>
  );
}
