import type { Item } from "./types";

export type Kind =
  | "folder"
  | "image"
  | "video"
  | "audio"
  | "pdf"
  | "document"
  | "spreadsheet"
  | "presentation"
  | "archive"
  | "code"
  | "text"
  | "markdown"
  | "font"
  | "disk"
  | "app"
  | "file";

const byExt: Record<string, Kind> = {
  // images
  jpg: "image", jpeg: "image", png: "image", gif: "image", webp: "image", avif: "image", heic: "image", heif: "image",
  bmp: "image", tif: "image", tiff: "image", svg: "image", ico: "image", raw: "image", dng: "image", cr2: "image", nef: "image", arw: "image", psd: "image",
  // video
  mp4: "video", m4v: "video", mov: "video", mkv: "video", webm: "video", avi: "video", wmv: "video", flv: "video", mpg: "video", mpeg: "video", ts: "code", mts: "video", m2ts: "video",
  // audio
  mp3: "audio", m4a: "audio", aac: "audio", flac: "audio", wav: "audio", ogg: "audio", oga: "audio", opus: "audio", aiff: "audio", aif: "audio", wma: "audio", alac: "audio",
  // docs
  pdf: "pdf",
  doc: "document", docx: "document", odt: "document", rtf: "document", pages: "document",
  xls: "spreadsheet", xlsx: "spreadsheet", ods: "spreadsheet", csv: "spreadsheet", tsv: "spreadsheet", numbers: "spreadsheet",
  ppt: "presentation", pptx: "presentation", odp: "presentation", key: "presentation",
  // archives
  zip: "archive", rar: "archive", "7z": "archive", tar: "archive", gz: "archive", tgz: "archive", bz2: "archive", xz: "archive", zst: "archive",
  // disk images
  iso: "disk", dmg: "disk", img: "disk", vhd: "disk", vmdk: "disk", qcow2: "disk",
  // apps
  app: "app", exe: "app", msi: "app", deb: "app", rpm: "app", apk: "app", pkg: "app", appimage: "app",
  // text / markdown
  txt: "text", log: "text", ini: "text", cfg: "text", conf: "text", env: "text", nfo: "text",
  md: "markdown", markdown: "markdown", mdx: "markdown",
  // code
  js: "code", mjs: "code", cjs: "code", jsx: "code", tsx: "code", json: "code", jsonc: "code", yaml: "code", yml: "code", toml: "code", xml: "code",
  html: "code", htm: "code", css: "code", scss: "code", sass: "code", less: "code",
  go: "code", rs: "code", py: "code", rb: "code", php: "code", java: "code", kt: "code", swift: "code", c: "code", h: "code", cpp: "code", hpp: "code", cs: "code",
  sh: "code", bash: "code", zsh: "code", fish: "code", ps1: "code", sql: "code", lua: "code", dart: "code", vue: "code", svelte: "code", dockerfile: "code", makefile: "code",
  // fonts
  ttf: "font", otf: "font", woff: "font", woff2: "font",
};

const textLike = new Set<Kind>(["text", "markdown", "code"]);

export function kindOf(item: Pick<Item, "isDir" | "mime" | "name" | "ext">): Kind {
  if (item.isDir) return "folder";
  const ext = (item.ext ?? item.name.split(".").pop() ?? "").toLowerCase();
  if (ext && byExt[ext]) return byExt[ext];
  const mime = item.mime ?? "";
  if (mime.startsWith("image/")) return "image";
  if (mime.startsWith("video/")) return "video";
  if (mime.startsWith("audio/")) return "audio";
  if (mime === "application/pdf") return "pdf";
  if (mime.startsWith("text/")) return "text";
  if (mime.includes("json") || mime.includes("xml") || mime.includes("javascript")) return "code";
  if (mime.includes("zip") || mime.includes("compressed") || mime.includes("tar")) return "archive";
  if (item.name.toLowerCase() === "dockerfile" || item.name.toLowerCase() === "makefile") return "code";
  return "file";
}

export const kindLabel: Record<Kind, string> = {
  folder: "Folder",
  image: "Image",
  video: "Video",
  audio: "Audio",
  pdf: "PDF document",
  document: "Document",
  spreadsheet: "Spreadsheet",
  presentation: "Presentation",
  archive: "Archive",
  code: "Source code",
  text: "Plain text",
  markdown: "Markdown",
  font: "Font",
  disk: "Disk image",
  app: "Application",
  file: "Document",
};

export function describe(item: Item): string {
  if (item.isDir) return "Folder";
  const ext = (item.ext ?? item.name.split(".").pop() ?? "").toUpperCase();
  const k = kindOf(item);
  if (k === "file" && ext && ext !== item.name.toUpperCase()) return `${ext} file`;
  if (k === "image" || k === "video" || k === "audio" || k === "code") return ext ? `${ext} ${kindLabel[k].toLowerCase()}` : kindLabel[k];
  return kindLabel[k];
}

export function isTextPreviewable(item: Item): boolean {
  return !item.isDir && (textLike.has(kindOf(item)) || item.mime.startsWith("text/")) && item.size <= 2_000_000;
}

export type PreviewMode = "image" | "video" | "audio" | "pdf" | "markdown" | "text" | "none";

export function previewMode(item: Item): PreviewMode {
  if (item.isDir) return "none";
  const k = kindOf(item);
  const ext = (item.ext ?? "").toLowerCase();
  if (k === "image") {
    // browsers render these natively; others need the server thumbnail
    if (["jpg", "jpeg", "png", "gif", "webp", "avif", "svg", "bmp", "ico"].includes(ext) || item.hasPreview) return "image";
    return "none";
  }
  if (k === "video") return "video";
  if (k === "audio") return "audio";
  if (k === "pdf") return "pdf";
  if (k === "markdown") return "markdown";
  if (isTextPreviewable(item)) return "text";
  return "none";
}

/** Whether the browser can show the raw file directly as an <img>. */
export function browserRendersImage(item: Item): boolean {
  const ext = (item.ext ?? item.name.split(".").pop() ?? "").toLowerCase();
  return ["jpg", "jpeg", "png", "gif", "webp", "avif", "svg", "bmp", "ico"].includes(ext);
}
