import { useQuery } from "@tanstack/react-query";
import { apiClient } from "../../api/client.ts";

export function HealthStatusCard() {
  const { data, isPending, isError } = useQuery({
    queryKey: ["healthz"],
    queryFn: async () => {
      const response = await apiClient.GET("/api/v1/healthz");
      if (!response.response.ok || response.data === undefined) {
        throw new Error("healthz request failed");
      }
      return response.data;
    },
  });

  if (isPending) {
    return (
      <section className="rounded-lg border border-zinc-800 bg-zinc-900/70 p-4">
        <p className="text-sm text-zinc-400">Checking control plane status...</p>
      </section>
    );
  }

  if (isError) {
    return (
      <section className="rounded-lg border border-red-900/60 bg-zinc-900/70 p-4">
        <p className="text-sm font-medium text-red-400">Control plane unreachable</p>
      </section>
    );
  }

  return (
    <section className="rounded-lg border border-zinc-800 bg-zinc-900/70 p-4">
      <div className="flex items-center justify-between gap-4">
        <div>
          <h2 className="text-sm font-medium text-zinc-100">Control Plane</h2>
          <p className="mt-1 text-xs text-zinc-400">Version {data.version}</p>
        </div>
        <div className="flex items-center gap-2 text-xs">
          <span className="rounded-md border border-emerald-800/80 bg-emerald-950/60 px-2 py-0.5 text-emerald-300">
            api: {data.status}
          </span>
          <span className="rounded-md border border-zinc-700 bg-zinc-800/80 px-2 py-0.5 text-zinc-300">
            db: {data.db}
          </span>
        </div>
      </div>
    </section>
  );
}
