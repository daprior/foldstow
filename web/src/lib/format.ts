const sizeUnits = ["B", "KB", "MB", "GB", "TB", "PB"];

export function formatBytes(n: number, digits = 1): string {
  if (!Number.isFinite(n) || n < 0) return "–";
  if (n < 1000) return `${n} B`;
  let i = 0;
  let v = n;
  while (v >= 1000 && i < sizeUnits.length - 1) {
    v /= 1000;
    i++;
  }
  const d = v >= 100 ? 0 : digits;
  return `${v.toLocaleString(undefined, { maximumFractionDigits: d, minimumFractionDigits: 0 })} ${sizeUnits[i]}`;
}

const dateTime = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "short",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});
const timeOnly = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const dateOnly = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short", year: "numeric" });
const weekday = new Intl.DateTimeFormat(undefined, { weekday: "long" });

/** Finder-style relative date: Today 14:32, Yesterday 09:10, Monday, 3 Nov 2026. */
export function formatDate(iso: string, style: "smart" | "full" = "smart"): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "–";
  if (style === "full") return dateTime.format(d);
  const now = new Date();
  const startToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const t = d.getTime();
  const day = 86_400_000;
  if (t >= startToday + 2 * day) return dateOnly.format(d);
  if (t >= startToday + day) return `Tomorrow ${timeOnly.format(d)}`;
  if (t >= startToday) return `Today ${timeOnly.format(d)}`;
  if (t >= startToday - day) return `Yesterday ${timeOnly.format(d)}`;
  if (t >= startToday - 6 * day) return `${weekday.format(d)} ${timeOnly.format(d)}`;
  return dateOnly.format(d);
}

export function pluralize(n: number, one: string, many: string): string {
  return `${n.toLocaleString()} ${n === 1 ? one : many}`;
}

export function splitName(name: string): { base: string; ext: string } {
  const i = name.lastIndexOf(".");
  if (i <= 0) return { base: name, ext: "" };
  return { base: name.slice(0, i), ext: name.slice(i) };
}

export function parentPath(path: string): string {
  const i = path.lastIndexOf("/");
  return i < 0 ? "" : path.slice(0, i);
}

export function joinPath(...parts: string[]): string {
  return parts
    .flatMap((p) => p.split("/"))
    .filter(Boolean)
    .join("/");
}

export function baseName(path: string): string {
  const i = path.lastIndexOf("/");
  return i < 0 ? path : path.slice(i + 1);
}

/** Pick a name that does not collide with existing ones: "Folder", "Folder 2", ... */
export function uniqueName(desired: string, existing: Set<string>): string {
  if (!existing.has(desired)) return desired;
  const { base, ext } = splitName(desired);
  for (let i = 2; i < 10_000; i++) {
    const candidate = `${base} ${i}${ext}`;
    if (!existing.has(candidate)) return candidate;
  }
  return `${base} ${Date.now()}${ext}`;
}
