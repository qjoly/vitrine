export function hashString(s: string): number {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

// Curated hues so generated colors stay tasteful in both themes.
const HUES = [12, 28, 42, 145, 168, 192, 214, 232, 258, 284, 318, 340];

export function colorFor(s: string): string {
  const h = HUES[hashString(s) % HUES.length];
  return `oklch(0.62 0.13 ${h})`;
}

export function gradientFor(s: string): string {
  const n = hashString(s);
  const h1 = HUES[n % HUES.length];
  const h2 = HUES[(n >>> 5) % HUES.length];
  const angle = (n >>> 9) % 360;
  return `linear-gradient(${angle}deg, oklch(0.93 0.045 ${h1}), oklch(0.86 0.07 ${h2}))`;
}

export function gradientForDark(s: string): string {
  const n = hashString(s);
  const h1 = HUES[n % HUES.length];
  const h2 = HUES[(n >>> 5) % HUES.length];
  const angle = (n >>> 9) % 360;
  return `linear-gradient(${angle}deg, oklch(0.27 0.04 ${h1}), oklch(0.34 0.07 ${h2}))`;
}
