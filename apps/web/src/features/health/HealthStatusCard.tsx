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
      <section className="border border-zinc-800/80 bg-zinc-900/30 px-4 py-3">
        <p className="text-xs text-zinc-400">Checking control plane status...</p>
      </section>
    );
  }

  if (isError) {
    return (
      <section
        role="alert"
        className="border border-red-900/60 bg-zinc-900/30 px-4 py-3"
      >
        <div className="flex items-center gap-2 text-xs text-red-400">
          <span className="h-1.5 w-1.5 rounded-full bg-red-400" />
          <span>Control plane unreachable</span>
        </div>
      </section>
    );
  }

  const isHealthy = data.db === "ok";
  const isDisabled = data.db === "disabled";

  const borderClass = isHealthy
    ? "border-zinc-800/80"
    : isDisabled
      ? "border-amber-900/60"
      : "border-red-900/60";
  const dotClass = isHealthy
    ? "bg-emerald-400"
    : isDisabled
      ? "bg-amber-400"
      : "bg-red-400";
  const dbTextClass = isHealthy
    ? "text-zinc-400"
    : isDisabled
      ? "text-amber-300"
      : "text-red-400";
  const dbLabel = isHealthy
    ? "db: ok"
    : isDisabled
      ? "db: disabled · degraded"
      : "SOURCE_UNAVAILABLE · db: unavailable";

  return (
    <section className={`border ${borderClass} bg-zinc-900/30 px-4 py-3`}>
      <div className="flex items-center justify-between gap-4">
        <div className="flex items-center gap-2.5">
          <span className={`h-1.5 w-1.5 rounded-full ${dotClass}`} />
          <span className="text-[13px] font-medium text-zinc-100">
            Control Plane
          </span>
          <span className="font-mono text-xs text-zinc-500">
            v{data.version}
          </span>
        </div>
        <div className="flex items-center gap-3 font-mono text-xs text-zinc-400">
          <span>api: {data.status}</span>
          <span className={dbTextClass}>{dbLabel}</span>
        </div>
      </div>
    </section>
  );
}
