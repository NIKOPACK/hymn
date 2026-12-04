import { useEffect, useRef } from "react";

interface KeyboardShortcutsOptions {
  enabled: boolean;
  onToggleCommandPalette: () => void;
  onNavigateDesk: () => void;
  onNavigateArena: () => void;
  onNavigateAccess?: () => void;
  onNavigatePipelines?: () => void;
  onCreateTask?: () => void;
  onEscape: () => void;
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  const tag = target.tagName.toLowerCase();
  return (
    tag === "input" ||
    tag === "textarea" ||
    tag === "select" ||
    target.isContentEditable
  );
}

export function useKeyboardShortcuts(options: KeyboardShortcutsOptions): void {
  const chordRef = useRef<{ key: string; at: number } | null>(null);

  useEffect(() => {
    if (!options.enabled) {
      return;
    }

    const handleKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        chordRef.current = null;
        options.onToggleCommandPalette();
        return;
      }

      if (event.key === "Escape") {
        chordRef.current = null;
        options.onEscape();
        return;
      }

      if (event.metaKey || event.ctrlKey || event.altKey || isEditableTarget(event.target)) {
        return;
      }

      const lower = event.key.toLowerCase();
      const now = Date.now();
      const prev = chordRef.current;

      if (prev !== null && prev.key === "g" && now - prev.at < 800) {
        if (lower === "1") {
          event.preventDefault();
          chordRef.current = null;
          options.onNavigateDesk();
          return;
        }
        if (lower === "2") {
          event.preventDefault();
          chordRef.current = null;
          options.onNavigateArena();
          return;
        }
        if (lower === "3" && options.onNavigateAccess !== undefined) {
          event.preventDefault();
          chordRef.current = null;
          options.onNavigateAccess();
          return;
        }
        if (lower === "4" && options.onNavigatePipelines !== undefined) {
          event.preventDefault();
          chordRef.current = null;
          options.onNavigatePipelines();
          return;
        }
      }

      if (lower === "g") {
        chordRef.current = { key: "g", at: now };
        return;
      }

      if (lower === "c" && options.onCreateTask !== undefined) {
        event.preventDefault();
        chordRef.current = null;
        options.onCreateTask();
        return;
      }

      chordRef.current = null;
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, [options]);
}
