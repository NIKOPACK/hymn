import { useMemo } from "react";

export type QrEcLevel = "M" | "L";

export interface EncodedQrMatrix {
  version: number;
  ecLevel: QrEcLevel;
  mask: number;
  size: number;
  modules: boolean[][];
}

interface QrVersionBlockSpec {
  version: number;
  ecLevel: QrEcLevel;
  totalCodewords: number;
  ecPerBlock: number;
  g1Blocks: number;
  g1Data: number;
  g2Blocks: number;
  g2Data: number;
}

// ISO/IEC 18004 Versions 1–10 capacity & EC block table (ECC M primary, ECC L fallback).
const QR_SPECS: ReadonlyArray<QrVersionBlockSpec> = [
  { version: 1, ecLevel: "M", totalCodewords: 26, ecPerBlock: 10, g1Blocks: 1, g1Data: 16, g2Blocks: 0, g2Data: 0 },
  { version: 2, ecLevel: "M", totalCodewords: 44, ecPerBlock: 16, g1Blocks: 1, g1Data: 28, g2Blocks: 0, g2Data: 0 },
  { version: 3, ecLevel: "M", totalCodewords: 70, ecPerBlock: 26, g1Blocks: 1, g1Data: 44, g2Blocks: 0, g2Data: 0 },
  { version: 4, ecLevel: "M", totalCodewords: 100, ecPerBlock: 18, g1Blocks: 2, g1Data: 32, g2Blocks: 0, g2Data: 0 },
  { version: 5, ecLevel: "M", totalCodewords: 134, ecPerBlock: 24, g1Blocks: 2, g1Data: 43, g2Blocks: 0, g2Data: 0 },
  { version: 6, ecLevel: "M", totalCodewords: 172, ecPerBlock: 16, g1Blocks: 4, g1Data: 27, g2Blocks: 0, g2Data: 0 },
  { version: 7, ecLevel: "M", totalCodewords: 196, ecPerBlock: 18, g1Blocks: 4, g1Data: 31, g2Blocks: 0, g2Data: 0 },
  { version: 8, ecLevel: "M", totalCodewords: 242, ecPerBlock: 22, g1Blocks: 2, g1Data: 38, g2Blocks: 2, g2Data: 39 },
  { version: 9, ecLevel: "M", totalCodewords: 292, ecPerBlock: 22, g1Blocks: 3, g1Data: 36, g2Blocks: 2, g2Data: 37 },
  { version: 10, ecLevel: "M", totalCodewords: 346, ecPerBlock: 26, g1Blocks: 4, g1Data: 43, g2Blocks: 1, g2Data: 44 },
  { version: 1, ecLevel: "L", totalCodewords: 26, ecPerBlock: 7, g1Blocks: 1, g1Data: 19, g2Blocks: 0, g2Data: 0 },
  { version: 2, ecLevel: "L", totalCodewords: 44, ecPerBlock: 10, g1Blocks: 1, g1Data: 34, g2Blocks: 0, g2Data: 0 },
  { version: 3, ecLevel: "L", totalCodewords: 70, ecPerBlock: 15, g1Blocks: 1, g1Data: 55, g2Blocks: 0, g2Data: 0 },
  { version: 4, ecLevel: "L", totalCodewords: 100, ecPerBlock: 20, g1Blocks: 1, g1Data: 80, g2Blocks: 0, g2Data: 0 },
  { version: 5, ecLevel: "L", totalCodewords: 134, ecPerBlock: 26, g1Blocks: 1, g1Data: 108, g2Blocks: 0, g2Data: 0 },
  { version: 6, ecLevel: "L", totalCodewords: 172, ecPerBlock: 18, g1Blocks: 2, g1Data: 68, g2Blocks: 0, g2Data: 0 },
  { version: 7, ecLevel: "L", totalCodewords: 196, ecPerBlock: 20, g1Blocks: 2, g1Data: 78, g2Blocks: 0, g2Data: 0 },
  { version: 8, ecLevel: "L", totalCodewords: 242, ecPerBlock: 24, g1Blocks: 2, g1Data: 97, g2Blocks: 0, g2Data: 0 },
  { version: 9, ecLevel: "L", totalCodewords: 292, ecPerBlock: 30, g1Blocks: 2, g1Data: 116, g2Blocks: 0, g2Data: 0 },
  { version: 10, ecLevel: "L", totalCodewords: 346, ecPerBlock: 18, g1Blocks: 2, g1Data: 68, g2Blocks: 2, g2Data: 69 },
];

const ALIGNMENT_CENTERS: Readonly<Record<number, ReadonlyArray<number>>> = {
  1: [],
  2: [6, 18],
  3: [6, 22],
  4: [6, 26],
  5: [6, 30],
  6: [6, 34],
  7: [6, 22, 38],
  8: [6, 24, 42],
  9: [6, 26, 46],
  10: [6, 28, 50],
};

const GF_EXP = new Uint8Array(512);
const GF_LOG = new Uint8Array(256);

(() => {
  let x = 1;
  for (let i = 0; i < 255; i += 1) {
    GF_EXP[i] = x;
    GF_LOG[x] = i;
    x <<= 1;
    if ((x & 0x100) !== 0) {
      x ^= 0x11d;
    }
  }
  for (let i = 255; i < 512; i += 1) {
    GF_EXP[i] = GF_EXP[i - 255] ?? 0;
  }
})();

function gfMul(a: number, b: number): number {
  if (a === 0 || b === 0) {
    return 0;
  }
  const sum = (GF_LOG[a] ?? 0) + (GF_LOG[b] ?? 0);
  return GF_EXP[sum] ?? 0;
}

function buildRsGenerator(ecLen: number): Uint8Array {
  let poly = new Uint8Array([1]);
  for (let i = 0; i < ecLen; i += 1) {
    const next = new Uint8Array(poly.length + 1);
    const root = GF_EXP[i] ?? 1;
    for (let j = 0; j < poly.length; j += 1) {
      const coeff = poly[j] ?? 0;
      next[j] = (next[j] ?? 0) ^ coeff;
      next[j + 1] = (next[j + 1] ?? 0) ^ gfMul(coeff, root);
    }
    poly = next;
  }
  return poly;
}

function computeRsRemainder(data: Uint8Array, ecLen: number): Uint8Array {
  const gen = buildRsGenerator(ecLen);
  const work = new Uint8Array(data.length + ecLen);
  work.set(data, 0);
  for (let i = 0; i < data.length; i += 1) {
    const factor = work[i] ?? 0;
    if (factor === 0) {
      continue;
    }
    for (let j = 1; j < gen.length; j += 1) {
      work[i + j] = (work[i + j] ?? 0) ^ gfMul(gen[j] ?? 0, factor);
    }
  }
  return work.slice(data.length);
}

function selectSpec(byteLen: number): QrVersionBlockSpec | null {
  for (const level of ["M", "L"] as const) {
    for (const spec of QR_SPECS) {
      if (spec.ecLevel !== level) {
        continue;
      }
      const totalDataCodewords =
        spec.g1Blocks * spec.g1Data + spec.g2Blocks * spec.g2Data;
      const countBits = spec.version >= 10 ? 16 : 8;
      const neededBits = 4 + countBits + byteLen * 8;
      if (neededBits <= totalDataCodewords * 8) {
        return spec;
      }
    }
  }
  return null;
}

function encodeDataAndEcCodewords(
  bytes: Uint8Array,
  spec: QrVersionBlockSpec,
): Uint8Array {
  const totalDataCodewords =
    spec.g1Blocks * spec.g1Data + spec.g2Blocks * spec.g2Data;
  const capacityBits = totalDataCodewords * 8;
  const bits: number[] = [];

  const pushBits = (val: number, width: number) => {
    for (let i = width - 1; i >= 0; i -= 1) {
      bits.push((val >> i) & 1);
    }
  };

  pushBits(0b0100, 4); // Byte mode
  pushBits(bytes.length, spec.version >= 10 ? 16 : 8);
  for (const b of bytes) {
    pushBits(b, 8);
  }

  // Terminator (up to 4 bits)
  for (let i = 0; i < 4 && bits.length < capacityBits; i += 1) {
    bits.push(0);
  }
  while (bits.length % 8 !== 0 && bits.length < capacityBits) {
    bits.push(0);
  }

  const dataBytes = new Uint8Array(totalDataCodewords);
  const bitCodewords = Math.floor(bits.length / 8);
  for (let i = 0; i < bitCodewords; i += 1) {
    let v = 0;
    for (let b = 0; b < 8; b += 1) {
      v = (v << 1) | (bits[i * 8 + b] ?? 0);
    }
    dataBytes[i] = v;
  }
  const pads = [0xec, 0x11] as const;
  for (let i = bitCodewords; i < totalDataCodewords; i += 1) {
    dataBytes[i] = pads[(i - bitCodewords) % 2] ?? 0xec;
  }

  const dataBlocks: Uint8Array[] = [];
  const ecBlocks: Uint8Array[] = [];
  let offset = 0;
  for (let i = 0; i < spec.g1Blocks; i += 1) {
    const blk = dataBytes.slice(offset, offset + spec.g1Data);
    offset += spec.g1Data;
    dataBlocks.push(blk);
    ecBlocks.push(computeRsRemainder(blk, spec.ecPerBlock));
  }
  for (let i = 0; i < spec.g2Blocks; i += 1) {
    const blk = dataBytes.slice(offset, offset + spec.g2Data);
    offset += spec.g2Data;
    dataBlocks.push(blk);
    ecBlocks.push(computeRsRemainder(blk, spec.ecPerBlock));
  }

  const out = new Uint8Array(spec.totalCodewords);
  let outIdx = 0;
  const maxDataLen = Math.max(spec.g1Data, spec.g2Data);
  for (let col = 0; col < maxDataLen; col += 1) {
    for (const blk of dataBlocks) {
      if (col < blk.length) {
        out[outIdx] = blk[col] ?? 0;
        outIdx += 1;
      }
    }
  }
  for (let col = 0; col < spec.ecPerBlock; col += 1) {
    for (const ec of ecBlocks) {
      out[outIdx] = ec[col] ?? 0;
      outIdx += 1;
    }
  }
  return out;
}

function createMatrix(size: number): boolean[][] {
  return Array.from({ length: size }, () => Array<boolean>(size).fill(false));
}

function placeFunctionPatterns(version: number): {
  modules: boolean[][];
  reserved: boolean[][];
} {
  const size = 17 + version * 4;
  const modules = createMatrix(size);
  const reserved = createMatrix(size);

  const setModule = (r: number, c: number, dark: boolean) => {
    const row = modules[r];
    const resRow = reserved[r];
    if (row !== undefined && resRow !== undefined) {
      row[c] = dark;
      resRow[c] = true;
    }
  };

  const placeFinder = (top: number, left: number) => {
    for (let dr = -1; dr <= 7; dr += 1) {
      for (let dc = -1; dc <= 7; dc += 1) {
        const rr = top + dr;
        const cc = left + dc;
        if (rr < 0 || rr >= size || cc < 0 || cc >= size) {
          continue;
        }
        const isSeparator = dr === -1 || dr === 7 || dc === -1 || dc === 7;
        const isDark =
          !isSeparator &&
          (dr === 0 ||
            dr === 6 ||
            dc === 0 ||
            dc === 6 ||
            (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4));
        setModule(rr, cc, isDark);
      }
    }
  };

  placeFinder(0, 0);
  placeFinder(0, size - 7);
  placeFinder(size - 7, 0);

  const centers = ALIGNMENT_CENTERS[version] ?? [];
  for (let i = 0; i < centers.length; i += 1) {
    for (let j = 0; j < centers.length; j += 1) {
      if (
        (i === 0 && j === 0) ||
        (i === 0 && j === centers.length - 1) ||
        (i === centers.length - 1 && j === 0)
      ) {
        continue;
      }
      const cy = centers[i] ?? 0;
      const cx = centers[j] ?? 0;
      for (let dr = -2; dr <= 2; dr += 1) {
        for (let dc = -2; dc <= 2; dc += 1) {
          const isDark =
            Math.abs(dr) === 2 || Math.abs(dc) === 2 || (dr === 0 && dc === 0);
          setModule(cy + dr, cx + dc, isDark);
        }
      }
    }
  }

  for (let i = 8; i < size - 8; i += 1) {
    const dark = i % 2 === 0;
    if (!(reserved[6]?.[i] ?? false)) {
      setModule(6, i, dark);
    }
    if (!(reserved[i]?.[6] ?? false)) {
      setModule(i, 6, dark);
    }
  }

  // Dark module & format reserve
  setModule(4 * version + 9, 8, true);
  for (let i = 0; i < 9; i += 1) {
    if (i !== 6) {
      if (reserved[8] !== undefined) reserved[8][i] = true;
      const colRow = reserved[i];
      if (colRow !== undefined) colRow[8] = true;
    }
  }
  for (let i = size - 8; i < size; i += 1) {
    if (reserved[8] !== undefined) reserved[8][i] = true;
    if (i >= size - 7) {
      const colRow = reserved[i];
      if (colRow !== undefined) colRow[8] = true;
    }
  }

  if (version >= 7) {
    let rem = version;
    for (let i = 0; i < 12; i += 1) {
      rem = (rem << 1) ^ ((rem >> 11) * 0x1f25);
    }
    const bits = (version << 12) | rem;
    for (let i = 0; i < 6; i += 1) {
      for (let j = 0; j < 3; j += 1) {
        const bitIdx = i * 3 + j;
        const dark = ((bits >> bitIdx) & 1) === 1;
        setModule(size - 11 + j, i, dark);
        setModule(i, size - 11 + j, dark);
      }
    }
  }

  return { modules, reserved };
}

function drawCodewords(
  modules: boolean[][],
  reserved: boolean[][],
  codewords: Uint8Array,
): void {
  const size = modules.length;
  const totalBits = codewords.length * 8;
  let bitIdx = 0;
  let upward = true;

  for (let rightCol = size - 1; rightCol >= 1; rightCol -= 2) {
    if (rightCol === 6) {
      rightCol = 5;
    }
    for (let step = 0; step < size; step += 1) {
      const r = upward ? size - 1 - step : step;
      for (let dx = 0; dx < 2; dx += 1) {
        const c = rightCol - dx;
        if (reserved[r]?.[c] ?? false) {
          continue;
        }
        let dark = false;
        if (bitIdx < totalBits) {
          const byteVal = codewords[bitIdx >> 3] ?? 0;
          dark = ((byteVal >> (7 - (bitIdx & 7))) & 1) === 1;
        }
        const row = modules[r];
        if (row !== undefined) {
          row[c] = dark;
        }
        bitIdx += 1;
      }
    }
    upward = !upward;
  }
}

function matchesMask(maskId: number, r: number, c: number): boolean {
  switch (maskId) {
    case 0:
      return (r + c) % 2 === 0;
    case 1:
      return r % 2 === 0;
    case 2:
      return c % 3 === 0;
    case 3:
      return (r + c) % 3 === 0;
    case 4:
      return (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
    case 5:
      return ((r * c) % 2) + ((r * c) % 3) === 0;
    case 6:
      return (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
    default:
      return (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
  }
}

function applyMaskAndFormat(
  baseModules: boolean[][],
  reserved: boolean[][],
  ecLevel: QrEcLevel,
  maskId: number,
): boolean[][] {
  const size = baseModules.length;
  const out = baseModules.map((row, r) =>
    row.map((val, c) =>
      (reserved[r]?.[c] ?? false)
        ? val
        : matchesMask(maskId, r, c)
          ? !val
          : val,
    ),
  );

  const ecBits = ecLevel === "L" ? 1 : 0;
  const data = (ecBits << 3) | maskId;
  let rem = data;
  for (let i = 0; i < 10; i += 1) {
    rem = (rem << 1) ^ ((rem >> 9) * 0x537);
  }
  const formatted = ((data << 10) | rem) ^ 0x5412;

  const setOut = (r: number, c: number, dark: boolean) => {
    const row = out[r];
    if (row !== undefined) {
      row[c] = dark;
    }
  };

  for (let i = 0; i < 15; i += 1) {
    const dark = ((formatted >> i) & 1) === 1;
    // Copy 1 (top-left)
    if (i < 6) {
      setOut(i, 8, dark);
    } else if (i < 8) {
      setOut(i + 1, 8, dark);
    } else if (i === 8) {
      setOut(8, 7, dark);
    } else {
      setOut(8, 14 - i, dark);
    }
    // Copy 2 (top-right / bottom-left)
    if (i < 8) {
      setOut(8, size - 1 - i, dark);
    } else {
      setOut(size - 15 + i, 8, dark);
    }
  }
  return out;
}

function computePenaltyScore(modules: boolean[][]): number {
  const size = modules.length;
  let penalty = 0;

  // Rule 1: 5+ consecutive same-color modules in rows/cols
  const scoreRuns = (getCell: (a: number, b: number) => boolean) => {
    for (let a = 0; a < size; a += 1) {
      let runColor = getCell(a, 0);
      let runLen = 1;
      for (let b = 1; b < size; b += 1) {
        const cur = getCell(a, b);
        if (cur === runColor) {
          runLen += 1;
        } else {
          if (runLen >= 5) {
            penalty += 3 + (runLen - 5);
          }
          runColor = cur;
          runLen = 1;
        }
      }
      if (runLen >= 5) {
        penalty += 3 + (runLen - 5);
      }
    }
  };
  scoreRuns((r, c) => modules[r]?.[c] ?? false);
  scoreRuns((c, r) => modules[r]?.[c] ?? false);

  // Rule 2: 2x2 same-color blocks
  for (let r = 0; r < size - 1; r += 1) {
    for (let c = 0; c < size - 1; c += 1) {
      const v = modules[r]?.[c] ?? false;
      if (
        (modules[r]?.[c + 1] ?? false) === v &&
        (modules[r + 1]?.[c] ?? false) === v &&
        (modules[r + 1]?.[c + 1] ?? false) === v
      ) {
        penalty += 3;
      }
    }
  }

  // Rule 3: finder-like 1:1:3:1:1:4 ratios
  const patternA = [true, false, true, true, true, false, true, false, false, false, false];
  const patternB = [false, false, false, false, true, false, true, true, true, false, true];
  const scoreFinderLike = (getCell: (a: number, b: number) => boolean) => {
    for (let a = 0; a < size; a += 1) {
      for (let b = 0; b <= size - 11; b += 1) {
        let matchA = true;
        let matchB = true;
        for (let k = 0; k < 11; k += 1) {
          const val = getCell(a, b + k);
          if (val !== patternA[k]) matchA = false;
          if (val !== patternB[k]) matchB = false;
          if (!matchA && !matchB) break;
        }
        if (matchA) penalty += 40;
        if (matchB) penalty += 40;
      }
    }
  };
  scoreFinderLike((r, c) => modules[r]?.[c] ?? false);
  scoreFinderLike((c, r) => modules[r]?.[c] ?? false);

  // Rule 4: dark module balance near 50%
  let darkCount = 0;
  for (const row of modules) {
    for (const cell of row) {
      if (cell) darkCount += 1;
    }
  }
  const pct = (darkCount * 100) / (size * size);
  const prev5 = Math.floor(pct / 5) * 5;
  const next5 = Math.ceil(pct / 5) * 5;
  penalty += Math.min(Math.abs(prev5 - 50) / 5, Math.abs(next5 - 50) / 5) * 10;

  return penalty;
}

export function encodeQrMatrix(value: string): EncodedQrMatrix | null {
  if (value === "") {
    return null;
  }
  const bytes = new TextEncoder().encode(value);
  const spec = selectSpec(bytes.length);
  if (spec === null) {
    return null;
  }
  const codewords = encodeDataAndEcCodewords(bytes, spec);
  const { modules: baseModules, reserved } = placeFunctionPatterns(spec.version);
  drawCodewords(baseModules, reserved, codewords);

  let bestMask = 0;
  let bestPenalty = Number.POSITIVE_INFINITY;
  let bestModules = baseModules;

  for (let mask = 0; mask < 8; mask += 1) {
    const candidate = applyMaskAndFormat(
      baseModules,
      reserved,
      spec.ecLevel,
      mask,
    );
    const penalty = computePenaltyScore(candidate);
    if (penalty < bestPenalty) {
      bestPenalty = penalty;
      bestMask = mask;
      bestModules = candidate;
    }
  }

  return {
    version: spec.version,
    ecLevel: spec.ecLevel,
    mask: bestMask,
    size: bestModules.length,
    modules: bestModules,
  };
}

interface QrCodeSvgProps {
  value: string;
  label?: string;
  className?: string;
}

export function QrCodeSvg({
  value,
  label = "QR code",
  className,
}: QrCodeSvgProps) {
  const encoded = useMemo(() => encodeQrMatrix(value), [value]);

  if (encoded === null) {
    return (
      <div
        role="img"
        aria-label={`${label} unavailable`}
        title="QR code payload too long to encode"
        className={
          className ??
          "flex h-14 w-14 shrink-0 items-center justify-center border border-zinc-700 bg-zinc-950 font-mono text-[9px] text-zinc-400"
        }
      >
        Too long
      </div>
    );
  }

  const quiet = 4;
  const viewSize = encoded.size + quiet * 2;
  const pathParts: string[] = [];
  for (let r = 0; r < encoded.size; r += 1) {
    const row = encoded.modules[r];
    if (row === undefined) {
      continue;
    }
    let c = 0;
    while (c < encoded.size) {
      if (row[c] === true) {
        let run = 1;
        while (c + run < encoded.size && row[c + run] === true) {
          run += 1;
        }
        pathParts.push(
          `M${String(c + quiet)},${String(r + quiet)}h${String(run)}v1h-${String(run)}z`,
        );
        c += run;
      } else {
        c += 1;
      }
    }
  }

  return (
    <svg
      role="img"
      aria-label={label}
      data-qr-version={String(encoded.version)}
      data-qr-ec={encoded.ecLevel}
      data-qr-mask={String(encoded.mask)}
      data-qr-size={String(encoded.size)}
      viewBox={`0 0 ${String(viewSize)} ${String(viewSize)}`}
      shapeRendering="crispEdges"
      className={
        className ??
        "h-14 w-14 shrink-0 border border-zinc-700 bg-white text-zinc-950"
      }
    >
      <rect width={viewSize} height={viewSize} fill="#ffffff" />
      <path d={pathParts.join("")} fill="#09090b" />
    </svg>
  );
}
