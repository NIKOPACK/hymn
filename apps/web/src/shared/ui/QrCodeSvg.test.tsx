import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { encodeQrMatrix, QrCodeSvg, type QrEcLevel } from "./QrCodeSvg.tsx";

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
  if (a === 0 || b === 0) return 0;
  return GF_EXP[(GF_LOG[a] ?? 0) + (GF_LOG[b] ?? 0)] ?? 0;
}

function verifyRsSyndromeZero(blockWithEc: Uint8Array, ecLen: number): boolean {
  for (let i = 0; i < ecLen; i += 1) {
    const root = GF_EXP[i] ?? 1;
    let acc = 0;
    for (const byteVal of blockWithEc) {
      acc = gfMul(acc, root) ^ byteVal;
    }
    if (acc !== 0) {
      return false;
    }
  }
  return true;
}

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

interface BlockLayout {
  totalCodewords: number;
  ecPerBlock: number;
  g1Blocks: number;
  g1Data: number;
  g2Blocks: number;
  g2Data: number;
}

const DECODER_LAYOUT: Readonly<Record<string, BlockLayout>> = {
  "1:M": { totalCodewords: 26, ecPerBlock: 10, g1Blocks: 1, g1Data: 16, g2Blocks: 0, g2Data: 0 },
  "2:M": { totalCodewords: 44, ecPerBlock: 16, g1Blocks: 1, g1Data: 28, g2Blocks: 0, g2Data: 0 },
  "3:M": { totalCodewords: 70, ecPerBlock: 26, g1Blocks: 1, g1Data: 44, g2Blocks: 0, g2Data: 0 },
  "4:M": { totalCodewords: 100, ecPerBlock: 18, g1Blocks: 2, g1Data: 32, g2Blocks: 0, g2Data: 0 },
  "5:M": { totalCodewords: 134, ecPerBlock: 24, g1Blocks: 2, g1Data: 43, g2Blocks: 0, g2Data: 0 },
  "6:M": { totalCodewords: 172, ecPerBlock: 16, g1Blocks: 4, g1Data: 27, g2Blocks: 0, g2Data: 0 },
  "7:M": { totalCodewords: 196, ecPerBlock: 18, g1Blocks: 4, g1Data: 31, g2Blocks: 0, g2Data: 0 },
  "8:M": { totalCodewords: 242, ecPerBlock: 22, g1Blocks: 2, g1Data: 38, g2Blocks: 2, g2Data: 39 },
  "9:M": { totalCodewords: 292, ecPerBlock: 22, g1Blocks: 3, g1Data: 36, g2Blocks: 2, g2Data: 37 },
  "10:M": { totalCodewords: 346, ecPerBlock: 26, g1Blocks: 4, g1Data: 43, g2Blocks: 1, g2Data: 44 },
  "8:L": { totalCodewords: 242, ecPerBlock: 24, g1Blocks: 2, g1Data: 97, g2Blocks: 0, g2Data: 0 },
  "9:L": { totalCodewords: 292, ecPerBlock: 30, g1Blocks: 2, g1Data: 116, g2Blocks: 0, g2Data: 0 },
  "10:L": { totalCodewords: 346, ecPerBlock: 18, g1Blocks: 2, g1Data: 68, g2Blocks: 2, g2Data: 69 },
};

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

function buildReservedMap(size: number, version: number): boolean[][] {
  const res = Array.from({ length: size }, () => Array<boolean>(size).fill(false));
  const markFinder = (top: number, left: number) => {
    for (let r = top - 1; r <= top + 7; r += 1) {
      for (let c = left - 1; c <= left + 7; c += 1) {
        const row = res[r];
        if (row !== undefined && c >= 0 && c < size) row[c] = true;
      }
    }
  };
  markFinder(0, 0);
  markFinder(0, size - 7);
  markFinder(size - 7, 0);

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
          const row = res[cy + dr];
          if (row !== undefined) row[cx + dc] = true;
        }
      }
    }
  }
  for (let i = 0; i < size; i += 1) {
    if (res[6] !== undefined) res[6][i] = true;
    const row = res[i];
    if (row !== undefined) row[6] = true;
  }
  for (let i = 0; i < 9; i += 1) {
    if (res[8] !== undefined) res[8][i] = true;
    const row = res[i];
    if (row !== undefined) row[8] = true;
  }
  for (let i = size - 8; i < size; i += 1) {
    if (res[8] !== undefined) res[8][i] = true;
    const row = res[i];
    if (row !== undefined) row[8] = true;
  }
  if (version >= 7) {
    for (let i = 0; i < 6; i += 1) {
      for (let j = 0; j < 3; j += 1) {
        const r1 = res[size - 11 + j];
        if (r1 !== undefined) r1[i] = true;
        const r2 = res[i];
        if (r2 !== undefined) r2[size - 11 + j] = true;
      }
    }
  }
  return res;
}

function decodeAndVerifyQr(modules: boolean[][]): {
  version: number;
  ecLevel: QrEcLevel;
  mask: number;
  text: string;
} {
  const size = modules.length;
  const version = (size - 17) / 4;

  // Read both copies of format information
  let fmt1 = 0;
  let fmt2 = 0;
  for (let i = 0; i < 15; i += 1) {
    const bit1 =
      i < 6
        ? (modules[i]?.[8] ?? false)
        : i < 8
          ? (modules[i + 1]?.[8] ?? false)
          : i === 8
            ? (modules[8]?.[7] ?? false)
            : (modules[8]?.[14 - i] ?? false);
    if (bit1) fmt1 |= 1 << i;

    const bit2 =
      i < 8
        ? (modules[8]?.[size - 1 - i] ?? false)
        : (modules[size - 15 + i]?.[8] ?? false);
    if (bit2) fmt2 |= 1 << i;
  }
  expect(fmt1).toBe(fmt2);

  const unmaskedFmt = fmt1 ^ 0x5412;
  const dataFmt = (unmaskedFmt >> 10) & 0x1f;
  const ecBits = (dataFmt >> 3) & 0x3;
  const mask = dataFmt & 0x7;
  const ecLevel: QrEcLevel = ecBits === 1 ? "L" : "M";

  const layout = DECODER_LAYOUT[`${String(version)}:${ecLevel}`];
  expect(layout).toBeDefined();
  if (layout === undefined) {
    throw new Error(`Missing decoder layout for V${String(version)}:${ecLevel}`);
  }

  const reserved = buildReservedMap(size, version);
  const bits: number[] = [];
  let upward = true;
  for (let rightCol = size - 1; rightCol >= 1; rightCol -= 2) {
    if (rightCol === 6) rightCol = 5;
    for (let step = 0; step < size; step += 1) {
      const r = upward ? size - 1 - step : step;
      for (let dx = 0; dx < 2; dx += 1) {
        const c = rightCol - dx;
        if (reserved[r]?.[c] ?? false) continue;
        const raw = modules[r]?.[c] ?? false;
        const unmasked = matchesMask(mask, r, c) ? !raw : raw;
        bits.push(unmasked ? 1 : 0);
      }
    }
    upward = !upward;
  }

  const codewords = new Uint8Array(layout.totalCodewords);
  for (let i = 0; i < layout.totalCodewords; i += 1) {
    let val = 0;
    for (let b = 0; b < 8; b += 1) {
      val = (val << 1) | (bits[i * 8 + b] ?? 0);
    }
    codewords[i] = val;
  }

  const blockLengths: number[] = [];
  for (let i = 0; i < layout.g1Blocks; i += 1) blockLengths.push(layout.g1Data);
  for (let i = 0; i < layout.g2Blocks; i += 1) blockLengths.push(layout.g2Data);

  const dataBlocks = blockLengths.map((len) => new Uint8Array(len));
  const ecBlocks = blockLengths.map(() => new Uint8Array(layout.ecPerBlock));
  let ptr = 0;
  const maxDataLen = Math.max(layout.g1Data, layout.g2Data);
  for (let col = 0; col < maxDataLen; col += 1) {
    for (const blk of dataBlocks) {
      if (col < blk.length) {
        blk[col] = codewords[ptr] ?? 0;
        ptr += 1;
      }
    }
  }
  for (let col = 0; col < layout.ecPerBlock; col += 1) {
    for (const ec of ecBlocks) {
      ec[col] = codewords[ptr] ?? 0;
      ptr += 1;
    }
  }

  const mergedData: number[] = [];
  for (let i = 0; i < dataBlocks.length; i += 1) {
    const dBlk = dataBlocks[i];
    const eBlk = ecBlocks[i];
    if (dBlk === undefined || eBlk === undefined) continue;
    const combined = new Uint8Array(dBlk.length + eBlk.length);
    combined.set(dBlk, 0);
    combined.set(eBlk, dBlk.length);
    expect(verifyRsSyndromeZero(combined, layout.ecPerBlock)).toBe(true);
    for (const b of dBlk) mergedData.push(b);
  }

  const dataBits: number[] = [];
  for (const byteVal of mergedData) {
    for (let b = 7; b >= 0; b -= 1) {
      dataBits.push((byteVal >> b) & 1);
    }
  }

  let cursor = 0;
  const readBits = (n: number): number => {
    let val = 0;
    for (let i = 0; i < n; i += 1) {
      val = (val << 1) | (dataBits[cursor] ?? 0);
      cursor += 1;
    }
    return val;
  };

  expect(readBits(4)).toBe(0b0100); // Byte mode
  const count = readBits(version >= 10 ? 16 : 8);
  const decodedBytes = new Uint8Array(count);
  for (let i = 0; i < count; i += 1) {
    decodedBytes[i] = readBits(8);
  }

  return {
    version,
    ecLevel,
    mask,
    text: new TextDecoder().decode(decodedBytes),
  };
}

describe("QrCodeSvg ISO/IEC 18004 encoder", () => {
  it("encodes short, medium, and long URLs (V1–V10) with zero RS syndrome and 4-module quiet zone", () => {
    const urls = [
      "https://hymn.dev/a",
      "https://artifacts.hymn.dev/team-1/mobile/build-42.ipa",
      `https://artifacts.hymn.dev/teams/11111111-1111-1111-1111-111111111111/candidates/install?${"k=v&".repeat(38)}`,
    ];

    for (const target of urls) {
      const encoded = encodeQrMatrix(target);
      expect(encoded).not.toBeNull();
      if (encoded === null) continue;

      const decoded = decodeAndVerifyQr(encoded.modules);
      expect(decoded.version).toBe(encoded.version);
      expect(decoded.ecLevel).toBe(encoded.ecLevel);
      expect(decoded.mask).toBe(encoded.mask);
      expect(decoded.text).toBe(target);
    }

    render(
      <QrCodeSvg
        value={urls[1] ?? ""}
        label="Binary install QR code"
      />,
    );
    const svg = screen.getByRole("img", { name: "Binary install QR code" });
    const qrSize = Number(svg.getAttribute("data-qr-size"));
    expect(qrSize).toBeGreaterThanOrEqual(21);
    expect(svg.getAttribute("viewBox")).toBe(
      `0 0 ${String(qrSize + 8)} ${String(qrSize + 8)}`,
    );
  });
});
