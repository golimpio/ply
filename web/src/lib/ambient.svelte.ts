// The page's projection light and ambient background extension: derived from the current
// hero artwork's bottom-edge and dominant colours (with item.art.color as an instant seed).

const HEX = /^#[0-9a-f]{6}$/i;
const SAMPLE_W = 24;
const SAMPLE_H = 14;

export interface AmbientPalette {
  color: string;
  edge: string;
}

const state = $state({
  itemColor: '',
  heroColor: '',
  heroEdge: '',
});

export const ambient = {
  get color(): string {
    return state.heroColor || state.itemColor;
  },
  get edge(): string {
    return state.heroEdge || (state.itemColor ? normalizeEdgeColor(state.itemColor) : '');
  },
};

function clamp(v: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, v));
}

function rgbToHex(r: number, g: number, b: number): string {
  const ch = (n: number) => clamp(Math.round(n), 0, 255).toString(16).padStart(2, '0');
  return `#${ch(r)}${ch(g)}${ch(b)}`;
}

function hexToRgb(hex: string): [number, number, number] | null {
  if (!HEX.test(hex)) return null;
  return [
    Number.parseInt(hex.slice(1, 3), 16),
    Number.parseInt(hex.slice(3, 5), 16),
    Number.parseInt(hex.slice(5, 7), 16),
  ];
}

function rgbToHsl(r: number, g: number, b: number): [number, number, number] {
  const rn = r / 255;
  const gn = g / 255;
  const bn = b / 255;
  const max = Math.max(rn, gn, bn);
  const min = Math.min(rn, gn, bn);
  const l = (max + min) / 2;
  if (max === min) return [0, 0, l];
  const d = max - min;
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
  let h = 0;
  if (max === rn) h = (gn - bn) / d + (gn < bn ? 6 : 0);
  else if (max === gn) h = (bn - rn) / d + 2;
  else h = (rn - gn) / d + 4;
  return [h / 6, s, l];
}

function hslToRgb(h: number, s: number, l: number): [number, number, number] {
  if (s === 0) {
    const v = l * 255;
    return [v, v, v];
  }
  const hue2rgb = (p: number, q: number, t: number) => {
    let tt = t;
    if (tt < 0) tt += 1;
    if (tt > 1) tt -= 1;
    if (tt < 1 / 6) return p + (q - p) * 6 * tt;
    if (tt < 1 / 2) return q;
    if (tt < 2 / 3) return p + (q - p) * (2 / 3 - tt) * 6;
    return p;
  };
  const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
  const p = 2 * l - q;
  return [hue2rgb(p, q, h + 1 / 3) * 255, hue2rgb(p, q, h) * 255, hue2rgb(p, q, h - 1 / 3) * 255];
}

/** Normalize any colour into an atmospheric tone suited for extending a hero edge into the room. */
export function normalizeEdgeColor(hex: string): string {
  const rgb = hexToRgb(hex);
  if (!rgb) return '';
  const [h, s, l] = rgbToHsl(rgb[0], rgb[1], rgb[2]);
  const sat = s <= 0.08 ? s : clamp(s, 0.12, 0.58);
  const light = s <= 0.08 ? clamp(l, 0.1, 0.18) : clamp(l, 0.18, 0.3);
  const [r, g, b] = hslToRgb(h, sat, light);
  return rgbToHex(r, g, b);
}

/**
 * Sample an artwork's bottom-edge background extension colour (`edge`) and vivid accent (`color`)
 * from an RGBA pixel grid. Pure function so tests can verify colour math without canvas.
 */
export function extractPalette(pixels: Uint8ClampedArray, width: number, height: number): AmbientPalette | null {
  if (!width || !height || pixels.length < width * height * 4) return null;

  const bottomStart = Math.floor(height * 0.58);
  let br = 0;
  let bg = 0;
  let bb = 0;
  let bw = 0;
  let or = 0;
  let og = 0;
  let ob = 0;
  let ow = 0;

  let bestScore = 0;
  let vr = 0;
  let vg = 0;
  let vb = 0;

  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const idx = (y * width + x) * 4;
      const a = pixels[idx + 3];
      if (a < 128) continue;
      const r = pixels[idx];
      const g = pixels[idx + 1];
      const b = pixels[idx + 2];
      const aw = a / 255;

      or += r * aw;
      og += g * aw;
      ob += b * aw;
      ow += aw;

      if (y >= bottomStart) {
        const rowWeight = (y - bottomStart + 1) * aw;
        br += r * rowWeight;
        bg += g * rowWeight;
        bb += b * rowWeight;
        bw += rowWeight;
      }

      const [, s, l] = rgbToHsl(r, g, b);
      if (l >= 0.08 && l <= 0.92 && s > 0.12) {
        const chromaScore = s * (1 - Math.abs(l - 0.45));
        if (chromaScore > bestScore) {
          bestScore = chromaScore;
          vr = r;
          vg = g;
          vb = b;
        }
      }
    }
  }

  if (ow === 0) return null;
  let er = bw > 0 ? br / bw : or / ow;
  let eg = bw > 0 ? bg / bw : og / ow;
  let eb = bw > 0 ? bb / bw : ob / ow;

  // If the bottom edge is near-black (letterboxed still), pull in the overall artwork mood.
  const [, , edgeL] = rgbToHsl(er, eg, eb);
  if (edgeL < 0.04) {
    er = er * 0.55 + (or / ow) * 0.45;
    eg = eg * 0.55 + (og / ow) * 0.45;
    eb = eb * 0.55 + (ob / ow) * 0.45;
  }

  const edge = normalizeEdgeColor(rgbToHex(er, eg, eb));
  const color = bestScore > 0 ? rgbToHex(vr, vg, vb) : edge;
  return { color, edge };
}

const paletteCache = new Map<string, AmbientPalette>();
let sharedCanvas: HTMLCanvasElement | null = null;

/** Sample a loaded hero artwork image on an offscreen canvas (cached by src). */
export function sampleArtwork(img: HTMLImageElement): AmbientPalette | null {
  const key = img.currentSrc || img.src;
  if (!key || !img.complete || img.naturalWidth <= 0) return null;
  const hit = paletteCache.get(key);
  if (hit) return hit;

  try {
    sharedCanvas ??= document.createElement('canvas');
    sharedCanvas.width = SAMPLE_W;
    sharedCanvas.height = SAMPLE_H;
    const ctx = sharedCanvas.getContext('2d', { willReadFrequently: true });
    if (!ctx) return null;
    ctx.drawImage(img, 0, 0, SAMPLE_W, SAMPLE_H);
    const data = ctx.getImageData(0, 0, SAMPLE_W, SAMPLE_H).data;
    const palette = extractPalette(data, SAMPLE_W, SAMPLE_H);
    if (palette) {
      if (paletteCache.size >= 64) {
        const oldest = paletteCache.keys().next().value;
        if (oldest !== undefined) paletteCache.delete(oldest);
      }
      paletteCache.set(key, palette);
    }
    return palette;
  } catch {
    return null;
  }
}

/** Tint the page with the colour returned by `pick` while the calling component is mounted. */
export function useAmbient(pick: () => string | undefined | null): void {
  $effect(() => {
    const c = pick();
    state.itemColor = c && HEX.test(c) ? c : '';
  });
  $effect(() => () => {
    state.itemColor = '';
  });
}

/** Set the hero artwork's extracted palette while `<Hero>` is mounted. */
export function useHeroAmbient(): {
  apply(img: HTMLImageElement): void;
  reset(): void;
} {
  const reset = () => {
    state.heroColor = '';
    state.heroEdge = '';
  };
  $effect(() => reset);
  return {
    apply(img: HTMLImageElement) {
      const palette = sampleArtwork(img);
      if (palette) {
        state.heroColor = palette.color;
        state.heroEdge = palette.edge;
      }
    },
    reset,
  };
}
