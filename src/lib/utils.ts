export const isAndroid =
  typeof navigator !== "undefined" && /Android/i.test(navigator.userAgent);

export const isWindows =
  typeof navigator !== "undefined" &&
  !isAndroid &&
  /Windows/i.test(navigator.userAgent);

export const isLinux =
  typeof navigator !== "undefined" &&
  !isAndroid &&
  /Linux/i.test(navigator.userAgent);

export function cn(...values: Array<string | false | null | undefined>) {
  return values.filter(Boolean).join(" ");
}

export function formatBytes(bytes: number) {
  if (!bytes) return "—";
  const units = ["B", "KB", "MB", "GB"];
  let value = bytes;
  let i = 0;
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024;
    i += 1;
  }
  return `${value.toFixed(value >= 10 || i === 0 ? 0 : 1)} ${units[i]}`;
}

export function formatDuration(startedAt: number | null, now = Date.now()) {
  if (!startedAt) return "—";
  const seconds = Math.max(0, Math.floor((now - startedAt) / 1000));
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = seconds % 60;
  if (h > 0) return `${h} 小时 ${m} 分`;
  if (m > 0) return `${m} 分 ${s} 秒`;
  return `${s} 秒`;
}

export function formatDate(value: string) {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(
    date.getDate(),
  ).padStart(2, "0")}`;
}

export function shortPath(path: string, keep = 34) {
  if (!path) return "未选择";
  if (path.length <= keep) return path;
  return `…${path.slice(-keep)}`;
}

export function pingTone(ping: number | null) {
  if (ping == null) return "text-muted";
  if (ping < 120) return "text-ok";
  if (ping < 300) return "text-warn";
  return "text-danger";
}
