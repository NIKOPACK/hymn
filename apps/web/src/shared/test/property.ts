export interface Rng {
  next(): number;
  int(min: number, max: number): number;
  bool(probability?: number): boolean;
  pick<T>(items: readonly T[]): T;
  shuffle<T>(items: readonly T[]): T[];
  subset<T>(items: readonly T[]): T[];
  alphaNum(length: number): string;
}

const ALPHANUM =
  "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789";

export function createRng(seed: number): Rng {
  let state = seed >>> 0;
  if (state === 0) {
    state = 0x9e3779b9;
  }

  const next = (): number => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = Math.imul(state ^ (state >>> 15), 1 | state);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };

  const int = (min: number, max: number): number => {
    if (max < min) {
      throw new Error(`Invalid int range [${String(min)}, ${String(max)}]`);
    }
    return min + Math.floor(next() * (max - min + 1));
  };

  const bool = (probability = 0.5): boolean => next() < probability;

  const pick = <T,>(items: readonly T[]): T => {
    if (items.length === 0) {
      throw new Error("Cannot pick from empty array");
    }
    const item = items[int(0, items.length - 1)];
    if (item === undefined) {
      throw new Error("Picked item out of bounds");
    }
    return item;
  };

  const shuffle = <T,>(items: readonly T[]): T[] => {
    const copy = [...items];
    for (let i = copy.length - 1; i > 0; i -= 1) {
      const j = int(0, i);
      const a = copy[i];
      const b = copy[j];
      if (a !== undefined && b !== undefined) {
        copy[i] = b;
        copy[j] = a;
      }
    }
    return copy;
  };

  const subset = <T,>(items: readonly T[]): T[] =>
    items.filter(() => bool());

  const alphaNum = (length: number): string => {
    let out = "";
    for (let i = 0; i < length; i += 1) {
      const ch = ALPHANUM[int(0, ALPHANUM.length - 1)];
      if (ch !== undefined) {
        out += ch;
      }
    }
    return out;
  };

  return {
    next,
    int,
    bool,
    pick,
    shuffle,
    subset,
    alphaNum,
  };
}

function wrapFailure(seed: number, trial: number, err: unknown): Error {
  const detail = err instanceof Error ? err.message : String(err);
  return new Error(
    `[property seed=${String(seed)} trial=${String(trial)}] ${detail}`,
    err instanceof Error ? { cause: err } : undefined,
  );
}

export function forAll(
  seed: number,
  trials: number,
  fn: (rng: Rng, trial: number) => void,
): void {
  const rng = createRng(seed);
  for (let trial = 0; trial < trials; trial += 1) {
    try {
      fn(rng, trial);
    } catch (err) {
      throw wrapFailure(seed, trial, err);
    }
  }
}

export async function forAllAsync(
  seed: number,
  trials: number,
  fn: (rng: Rng, trial: number) => Promise<void>,
): Promise<void> {
  const rng = createRng(seed);
  for (let trial = 0; trial < trials; trial += 1) {
    try {
      await fn(rng, trial);
    } catch (err) {
      throw wrapFailure(seed, trial, err);
    }
  }
}
