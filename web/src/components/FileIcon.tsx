import { memo, useState } from "react";
import {
  Archive,
  Box,
  Code2,
  File,
  FileText,
  Film,
  HardDrive,
  Image as ImageIcon,
  Music,
  Presentation,
  Table2,
  Type,
  AlignLeft,
  Hash,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { clsx } from "clsx";
import type { Item } from "@/lib/types";
import { browserRendersImage, kindOf, type Kind } from "@/lib/filetypes";
import { previewUrl, rawUrl } from "@/lib/api";

/** Hue and glyph per kind. Chroma stays moderate so a folder full of mixed files reads calm. */
const kinds: Record<Kind, { hue: number; chroma: number; Glyph: LucideIcon }> = {
  folder: { hue: 240, chroma: 0.12, Glyph: File },
  image: { hue: 350, chroma: 0.16, Glyph: ImageIcon },
  video: { hue: 300, chroma: 0.15, Glyph: Film },
  audio: { hue: 45, chroma: 0.16, Glyph: Music },
  pdf: { hue: 25, chroma: 0.18, Glyph: FileText },
  document: { hue: 255, chroma: 0.16, Glyph: AlignLeft },
  spreadsheet: { hue: 150, chroma: 0.15, Glyph: Table2 },
  presentation: { hue: 60, chroma: 0.16, Glyph: Presentation },
  archive: { hue: 75, chroma: 0.07, Glyph: Archive },
  code: { hue: 285, chroma: 0.12, Glyph: Code2 },
  text: { hue: 250, chroma: 0.03, Glyph: AlignLeft },
  markdown: { hue: 250, chroma: 0.06, Glyph: Hash },
  font: { hue: 250, chroma: 0.02, Glyph: Type },
  disk: { hue: 250, chroma: 0.03, Glyph: HardDrive },
  app: { hue: 262, chroma: 0.17, Glyph: Box },
  file: { hue: 250, chroma: 0.02, Glyph: File },
};

export function kindColor(kind: Kind, l = 58): string {
  const k = kinds[kind];
  return `oklch(${l}% ${k.chroma} ${k.hue})`;
}

function Folder({ size }: { size: number }) {
  // Two-tone folder with a back tab. Proportions follow a 64x52 box.
  return (
    <svg width={size} height={size * (52 / 64)} viewBox="0 0 64 52" aria-hidden="true" style={{ display: "block" }}>
      <defs>
        <linearGradient id="fld-front" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="var(--folder-a)" />
          <stop offset="1" stopColor="var(--folder-b)" />
        </linearGradient>
      </defs>
      <path d="M3 9.5C3 6.46 5.46 4 8.5 4h14.2c1.63 0 3.17.72 4.21 1.97L30 9.5h25.5c3.04 0 5.5 2.46 5.5 5.5v2H3V9.5Z" fill="var(--folder-tab)" />
      <rect x="3" y="13" width="58" height="35" rx="5.5" fill="url(#fld-front)" />
      <rect x="3.5" y="13.5" width="57" height="34" rx="5" fill="none" stroke="white" strokeOpacity="0.35" />
    </svg>
  );
}

function Document({ kind, size, ext }: { kind: Kind; size: number; ext: string }) {
  const { Glyph } = kinds[kind];
  const color = kindColor(kind);
  const showLabel = size >= 56 && ext && ext.length <= 5;
  // Page is 52 wide x 64 tall inside a size x size box.
  return (
    <svg width={size} height={size} viewBox="0 0 64 64" aria-hidden="true" style={{ display: "block" }}>
      <defs>
        <linearGradient id="pg" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="var(--doc-a)" />
          <stop offset="1" stopColor="var(--doc-b)" />
        </linearGradient>
        <filter id="pg-shadow" x="-20%" y="-10%" width="140%" height="130%">
          <feDropShadow dx="0" dy="1.5" stdDeviation="1.5" floodColor="oklch(20% 0.02 262)" floodOpacity="0.18" />
        </filter>
      </defs>
      <g filter="url(#pg-shadow)">
        <path d="M11 6.5A4.5 4.5 0 0 1 15.5 2H40l13 13v42.5a4.5 4.5 0 0 1-4.5 4.5h-33A4.5 4.5 0 0 1 11 57.5v-51Z" fill="url(#pg)" />
      </g>
      <path d="M11 6.5A4.5 4.5 0 0 1 15.5 2H40l13 13v42.5a4.5 4.5 0 0 1-4.5 4.5h-33A4.5 4.5 0 0 1 11 57.5v-51Z" fill="none" stroke="var(--doc-stroke)" strokeWidth="0.75" />
      <path d="M40 2v9a4 4 0 0 0 4 4h9" fill="var(--doc-fold)" stroke="var(--doc-stroke)" strokeWidth="0.75" />
      <foreignObject x="18" y={showLabel ? 16 : 20} width="28" height="28">
        <div style={{ width: 28, height: 28, display: "flex", alignItems: "center", justifyContent: "center", color }}>
          <Glyph size={22} strokeWidth={1.75} />
        </div>
      </foreignObject>
      {showLabel && (
        <text x="32" y="53.5" textAnchor="middle" fontSize="9.5" fontWeight="700" letterSpacing="0.3" fill={color} style={{ fontFamily: "var(--font-sans)" }}>
          {ext.toUpperCase()}
        </text>
      )}
    </svg>
  );
}

function Thumb({ item, source, size }: { item: Item; source: string; size: number }) {
  const [failed, setFailed] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const ext = (item.ext ?? "").toLowerCase();
  if (failed) return <Document kind="image" size={size} ext={ext} />;
  const px = size >= 160 ? 512 : size >= 80 ? 256 : 128;
  const src = item.hasPreview ? previewUrl(source, item.path, px) : rawUrl(source, item.path, { inline: true });
  return (
    <div className="relative flex items-center justify-center" style={{ width: size, height: size }}>
      <img
        src={src}
        alt=""
        loading="lazy"
        decoding="async"
        draggable={false}
        onLoad={() => setLoaded(true)}
        onError={() => setFailed(true)}
        className={clsx("max-h-full max-w-full rounded-[4px] object-contain transition-opacity duration-300", loaded ? "opacity-100" : "opacity-0")}
        style={{ boxShadow: "0 0 0 1px var(--line), var(--shadow-sm)" }}
      />
      {!loaded && <div className="skeleton absolute inset-[12%] rounded-[4px]" />}
    </div>
  );
}

export interface FileIconProps {
  item: Item;
  source: string;
  size?: number;
  /** Render thumbnails for images when possible. */
  thumbs?: boolean;
  className?: string;
}

/** The file icon system. Small sizes use a glyph; large sizes use the authored document / folder. */
export const FileIcon = memo(function FileIcon({ item, source, size = 16, thumbs = true, className }: FileIconProps) {
  const kind = kindOf(item);
  const ext = (item.ext ?? item.name.split(".").pop() ?? "").toLowerCase();

  if (kind === "image" && thumbs && (item.hasPreview || browserRendersImage(item)) && size >= 24) {
    return (
      <div className={clsx("flex shrink-0 items-center justify-center", className)} style={{ width: size, height: size }}>
        <Thumb item={item} source={source} size={size} />
      </div>
    );
  }

  if (size < 28) {
    if (kind === "folder") {
      return (
        <div className={clsx("flex shrink-0 items-center justify-center", className)} style={{ width: size, height: size }}>
          <Folder size={size} />
        </div>
      );
    }
    const { Glyph } = kinds[kind];
    return (
      <div className={clsx("flex shrink-0 items-center justify-center", className)} style={{ width: size, height: size, color: kindColor(kind, 55) }}>
        <Glyph size={Math.round(size * 0.85)} strokeWidth={1.75} />
      </div>
    );
  }

  return (
    <div className={clsx("flex shrink-0 items-center justify-center", className)} style={{ width: size, height: size }}>
      {kind === "folder" ? <Folder size={size} /> : <Document kind={kind} size={size} ext={ext} />}
    </div>
  );
});
