interface BudgetRingProps {
  percentUsed: number;
  status: "ok" | "warning" | "exceeded";
  usedCents: number;
  limitCents: number;
  currentRpm?: number;
  rpmLimit?: number;
  onClick?: () => void;
}

function formatCents(cents: number): string {
  return `$${(cents / 100).toFixed(2)}`;
}

export function BudgetRing({
  percentUsed,
  status,
  usedCents,
  limitCents,
  currentRpm,
  rpmLimit,
  onClick,
}: BudgetRingProps) {
  const radius = 5.25;
  const circumference = 2 * Math.PI * radius;
  const clamped = Math.max(0, Math.min(100, percentUsed));
  const strokeDashoffset = circumference - (clamped / 100) * circumference;

  const strokeClass =
    status === "exceeded"
      ? "text-red-400"
      : status === "warning"
        ? "text-amber-400"
        : "text-emerald-400";

  const labelClass =
    status === "exceeded"
      ? "border-red-900/70 bg-red-950/30 text-red-300"
      : status === "warning"
        ? "border-amber-900/70 bg-amber-950/30 text-amber-300"
        : "border-zinc-800 bg-zinc-900/40 text-zinc-300";

  const tooltip = [
    `Budget: ${formatCents(usedCents)} / ${formatCents(limitCents)} (${percentUsed.toFixed(0)}%)`,
    rpmLimit !== undefined && rpmLimit > 0 && currentRpm !== undefined
      ? `RPM: ${String(currentRpm)}/${String(rpmLimit)}`
      : null,
  ]
    .filter((x): x is string => x !== null)
    .join(" · ");

  const content = (
    <>
      <svg
        width="14"
        height="14"
        viewBox="0 0 14 14"
        aria-hidden="true"
        className="-rotate-90"
      >
        <circle
          cx="7"
          cy="7"
          r={radius}
          fill="none"
          stroke="currentColor"
          strokeWidth="1.5"
          className="text-zinc-800"
        />
        <circle
          cx="7"
          cy="7"
          r={radius}
          fill="none"
          stroke="currentColor"
          strokeWidth="1.5"
          strokeLinecap="round"
          strokeDasharray={circumference}
          strokeDashoffset={strokeDashoffset}
          className={strokeClass}
        />
      </svg>
      <span className="font-mono text-[11px] tabular-nums">
        {percentUsed.toFixed(0)}%
      </span>
    </>
  );

  if (onClick !== undefined) {
    return (
      <button
        type="button"
        title={tooltip}
        aria-label={`Model budget ${percentUsed.toFixed(0)}% used`}
        onClick={onClick}
        className={`inline-flex items-center gap-1.5 border px-2 py-1 transition-colors hover:border-zinc-600 ${labelClass}`}
      >
        {content}
      </button>
    );
  }

  return (
    <span
      title={tooltip}
      aria-label={`Model budget ${percentUsed.toFixed(0)}% used`}
      className={`inline-flex items-center gap-1.5 border px-2 py-0.5 ${labelClass}`}
    >
      {content}
    </span>
  );
}
