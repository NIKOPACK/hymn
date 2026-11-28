import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { HealthStatusCard } from "../features/health/HealthStatusCard.tsx";
import { ArenaIcon, DeskIcon, SettingsIcon } from "../shared/ui/Icons.tsx";

type ViewKey = "desk" | "arena";

function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
      },
    },
  });
}

export function Shell() {
  const [activeView, setActiveView] = useState<ViewKey>("desk");

  return (
    <div className="flex min-h-screen bg-zinc-950 text-zinc-100">
      <aside
        aria-label="Primary navigation"
        className="flex w-14 flex-col items-center justify-between border-r border-zinc-800/80 bg-zinc-950 py-3"
      >
        <div className="flex flex-col items-center gap-2">
          <button
            type="button"
            aria-label="My Desk"
            title="My Desk"
            aria-pressed={activeView === "desk"}
            onClick={() => {
              setActiveView("desk");
            }}
            className={`flex h-9 w-9 items-center justify-center rounded-md transition-colors ${
              activeView === "desk"
                ? "bg-zinc-800 text-zinc-50"
                : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
            }`}
          >
            <DeskIcon className="h-5 w-5" />
          </button>

          <button
            type="button"
            aria-label="Branch Arena"
            title="Branch Arena"
            aria-pressed={activeView === "arena"}
            onClick={() => {
              setActiveView("arena");
            }}
            className={`flex h-9 w-9 items-center justify-center rounded-md transition-colors ${
              activeView === "arena"
                ? "bg-zinc-800 text-zinc-50"
                : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
            }`}
          >
            <ArenaIcon className="h-5 w-5" />
          </button>
        </div>

        <button
          type="button"
          aria-label="Capability Blocks Settings"
          title="Capability Blocks Settings"
          className="flex h-9 w-9 items-center justify-center rounded-md text-zinc-400 transition-colors hover:bg-zinc-900 hover:text-zinc-200"
        >
          <SettingsIcon className="h-5 w-5" />
        </button>
      </aside>

      <main className="flex-1 p-6">
        <header className="mb-6 flex items-center justify-between border-b border-zinc-800/80 pb-4">
          <div>
            <h1 className="text-base font-semibold tracking-tight text-zinc-100">
              {activeView === "desk" ? "My Desk" : "Branch Arena"}
            </h1>
            <p className="mt-0.5 text-xs text-zinc-400">
              Hymn Day-0 progressive shell
            </p>
          </div>
        </header>

        <div className="max-w-xl">
          <HealthStatusCard />
        </div>
      </main>
    </div>
  );
}

export function App() {
  const [queryClient] = useState(createQueryClient);

  return (
    <QueryClientProvider client={queryClient}>
      <Shell />
    </QueryClientProvider>
  );
}
