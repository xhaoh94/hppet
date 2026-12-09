export type ResolvedTheme = "dark" | "light";

export const ACCENT_STORAGE_KEY = "hppet-accent";

export interface AccentPreset {
  name: string;
  color: string;
}

export const ACCENT_PRESETS: AccentPreset[] = [
  { name: "青色", color: "#06b6d4" },
  { name: "蓝色", color: "#3b82f6" },
  { name: "绿色", color: "#10b981" },
  { name: "紫色", color: "#8b5cf6" },
  { name: "粉色", color: "#ec4899" },
  { name: "橙色", color: "#f97316" },
];

const BRAND_VARS = [
  "--c-brand",
  "--c-brand-rgb",
  "--c-brand-2",
  "--c-brand-2-rgb",
  "--c-brand-soft",
  "--c-brand-soft-rgb",
] as const;

const isHex = (value: string) => /^#[0-9a-f]{6}$/i.test(value);

const clamp = (value: number, min: number, max: number) =>
  Math.min(max, Math.max(min, value));

function hexToRgb(hex: string): [number, number, number] | null {
  if (!isHex(hex)) return null;
  return [
    parseInt(hex.slice(1, 3), 16),
    parseInt(hex.slice(3, 5), 16),
    parseInt(hex.slice(5, 7), 16),
  ];
}

function rgbToHsl(r: number, g: number, b: number): [number, number, number] {
  const rr = r / 255;
  const gg = g / 255;
  const bb = b / 255;
  const max = Math.max(rr, gg, bb);
  const min = Math.min(rr, gg, bb);
  const l = (max + min) / 2;
  if (max === min) return [0, 0, l * 100];

  const d = max - min;
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
  let h = 0;
  if (max === rr) h = (gg - bb) / d + (gg < bb ? 6 : 0);
  else if (max === gg) h = (bb - rr) / d + 2;
  else h = (rr - gg) / d + 4;
  return [h * 60, s * 100, l * 100];
}

function hslToRgb(h: number, s: number, l: number): [number, number, number] {
  const hh = (((h % 360) + 360) % 360) / 360;
  const ss = clamp(s, 0, 100) / 100;
  const ll = clamp(l, 0, 100) / 100;
  if (ss === 0) {
    const v = Math.round(ll * 255);
    return [v, v, v];
  }

  const q = ll < 0.5 ? ll * (1 + ss) : ll + ss - ll * ss;
  const p = 2 * ll - q;
  const channel = (t: number) => {
    let tt = t;
    if (tt < 0) tt += 1;
    if (tt > 1) tt -= 1;
    if (tt < 1 / 6) return p + (q - p) * 6 * tt;
    if (tt < 1 / 2) return q;
    if (tt < 2 / 3) return p + (q - p) * (2 / 3 - tt) * 6;
    return p;
  };

  return [
    Math.round(channel(hh + 1 / 3) * 255),
    Math.round(channel(hh) * 255),
    Math.round(channel(hh - 1 / 3) * 255),
  ];
}

const toHex = ([r, g, b]: [number, number, number]) =>
  `#${[r, g, b]
    .map((v) => clamp(Math.round(v), 0, 255).toString(16).padStart(2, "0"))
    .join("")}`;

const toRgbVar = ([r, g, b]: [number, number, number]) => `${r} ${g} ${b}`;

function mixHex(a: string, b: string, weight: number): string {
  const ca = hexToRgb(a);
  const cb = hexToRgb(b);
  if (!ca || !cb) return a;
  const t = clamp(weight, 0, 1);
  return toHex([
    ca[0] + (cb[0] - ca[0]) * t,
    ca[1] + (cb[1] - ca[1]) * t,
    ca[2] + (cb[2] - ca[2]) * t,
  ]);
}

export function readAccent(): string | null {
  if (typeof localStorage === "undefined") return null;
  const saved = localStorage.getItem(ACCENT_STORAGE_KEY);
  return saved && isHex(saved) ? saved.toLowerCase() : null;
}

/**
 * 把用户选的颜色转成当前明暗主题可用的品牌色。
 * 深色主题提亮、浅色主题压暗，避免自定义颜色在主色文字上看不清。
 */
export function applyAccent(accent: string | null, theme: ResolvedTheme) {
  if (typeof document === "undefined") return;
  const root = document.documentElement;

  if (!accent) {
    for (const name of BRAND_VARS) root.style.removeProperty(name);
    return;
  }

  const base = hexToRgb(accent);
  if (!base) return;

  const [h, s, rawL] = rgbToHsl(...base);
  const l = theme === "dark" ? clamp(rawL, 45, 62) : clamp(rawL, 28, 45);
  const brand = hslToRgb(h, s, l);
  const brand2 = hslToRgb(
    h + 18,
    s,
    theme === "dark" ? clamp(l + 6, 0, 78) : clamp(l - 5, 22, 45),
  );
  const soft = mixHex(
    toHex(brand),
    theme === "dark" ? "#0d1219" : "#ffffff",
    theme === "dark" ? 0.16 : 0.12,
  );
  const softRgb = hexToRgb(soft);

  root.style.setProperty("--c-brand", toHex(brand));
  root.style.setProperty("--c-brand-rgb", toRgbVar(brand));
  root.style.setProperty("--c-brand-2", toHex(brand2));
  root.style.setProperty("--c-brand-2-rgb", toRgbVar(brand2));
  root.style.setProperty("--c-brand-soft", soft);
  if (softRgb) root.style.setProperty("--c-brand-soft-rgb", toRgbVar(softRgb));
}