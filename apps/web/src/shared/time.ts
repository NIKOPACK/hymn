export function formatCountdownMmSs(
  expiresAtIso: string,
  nowMs: number,
): { label: string; expired: boolean } {
  const expiresMs = Date.parse(expiresAtIso);
  if (Number.isNaN(expiresMs)) {
    return { label: "00:00", expired: true };
  }
  const remainingSec = Math.max(0, Math.floor((expiresMs - nowMs) / 1000));
  const mins = Math.floor(remainingSec / 60);
  const secs = remainingSec % 60;
  const label = `${String(mins).padStart(2, "0")}:${String(secs).padStart(2, "0")}`;
  return { label, expired: remainingSec <= 0 };
}
