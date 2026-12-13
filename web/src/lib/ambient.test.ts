import { describe, expect, it } from 'vitest';
import { extractPalette, normalizeEdgeColor } from './ambient.svelte';

function makeGrid(width: number, height: number, fill: (x: number, y: number) => [number, number, number, number?]): Uint8ClampedArray {
  const data = new Uint8ClampedArray(width * height * 4);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const [r, g, b, a = 255] = fill(x, y);
      const i = (y * width + x) * 4;
      data[i] = r;
      data[i + 1] = g;
      data[i + 2] = b;
      data[i + 3] = a;
    }
  }
  return data;
}

describe('ambient artwork palette', () => {
  it('samples distinct bottom-edge extension colours per artwork', () => {
    const crimson = extractPalette(makeGrid(8, 8, () => [140, 28, 32]), 8, 8);
    const teal = extractPalette(makeGrid(8, 8, () => [26, 108, 128]), 8, 8);

    expect(crimson).not.toBeNull();
    expect(teal).not.toBeNull();
    expect(crimson!.edge).not.toBe(teal!.edge);

    // Crimson edge retains warm red dominance; teal edge retains blue/green dominance.
    const crR = Number.parseInt(crimson!.edge.slice(1, 3), 16);
    const crB = Number.parseInt(crimson!.edge.slice(5, 7), 16);
    const teR = Number.parseInt(teal!.edge.slice(1, 3), 16);
    const teB = Number.parseInt(teal!.edge.slice(5, 7), 16);
    expect(crR).toBeGreaterThan(crB);
    expect(teB).toBeGreaterThan(teR);
  });

  it('weights the lower edge of the artwork for the background extension', () => {
    // Top half bright green, bottom half deep blue.
    const split = extractPalette(
      makeGrid(8, 10, (_x, y) => (y < 5 ? [40, 200, 40] : [20, 60, 140])),
      8,
      10,
    );
    expect(split).not.toBeNull();
    const g = Number.parseInt(split!.edge.slice(3, 5), 16);
    const b = Number.parseInt(split!.edge.slice(5, 7), 16);
    expect(b).toBeGreaterThan(g);
  });

  it('keeps bright or letterboxed edges atmospheric and safe for contrast', () => {
    const brightYellow = normalizeEdgeColor('#ffee44');
    const r = Number.parseInt(brightYellow.slice(1, 3), 16);
    const g = Number.parseInt(brightYellow.slice(3, 5), 16);
    const b = Number.parseInt(brightYellow.slice(5, 7), 16);
    // Normalized lightness stays well below 0.5 so white text remains legible in dark mode.
    expect((r + g + b) / (3 * 255)).toBeLessThan(0.45);

    const letterboxed = extractPalette(
      makeGrid(8, 10, (_x, y) => (y >= 8 ? [0, 0, 0] : [160, 40, 40])),
      8,
      10,
    );
    expect(letterboxed).not.toBeNull();
    const lr = Number.parseInt(letterboxed!.edge.slice(1, 3), 16);
    const lb = Number.parseInt(letterboxed!.edge.slice(5, 7), 16);
    expect(lr).toBeGreaterThan(lb);
  });

  it('returns null for empty or fully transparent pixel buffers', () => {
    expect(extractPalette(new Uint8ClampedArray(0), 0, 0)).toBeNull();
    expect(extractPalette(makeGrid(4, 4, () => [200, 50, 50, 0]), 4, 4)).toBeNull();
  });
});
