import { useEffect, useMemo, useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { ChevronLeft, ChevronRight, Download, ExternalLink, X } from "lucide-react";
import { renderMarkdown } from "@/lib/markdown";
import type { Item } from "@/lib/types";
import { api, previewUrl, rawUrl } from "@/lib/api";
import { browserRendersImage, describe, previewMode } from "@/lib/filetypes";
import { formatBytes, formatDate } from "@/lib/format";
import { FileIcon } from "./FileIcon";
import { Spinner, Kbd } from "./ui";
import { useBrowser } from "@/pages/browserContext";
import { Music } from "lucide-react";

export function QuickLook({ item, onClose, onStep }: { item: Item | null; onClose: () => void; onStep: (dir: 1 | -1) => void }) {
  const { source, items } = useBrowser();
  const index = item ? items.findIndex((i) => i.path === item.path) : -1;
  const files = items.filter((i) => !i.isDir);
  const pos = item ? files.findIndex((f) => f.path === item.path) : -1;

  useEffect(() => {
    if (!item) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" || e.key === " ") {
        e.preventDefault();
        onClose();
      } else if (e.key === "ArrowRight" || e.key === "ArrowDown") {
        e.preventDefault();
        onStep(1);
      } else if (e.key === "ArrowLeft" || e.key === "ArrowUp") {
        e.preventDefault();
        onStep(-1);
      }
    };
    window.addEventListener("keydown", onKey, { capture: true });
    return () => window.removeEventListener("keydown", onKey, { capture: true });
  }, [item, onClose, onStep]);

  return (
    <AnimatePresence>
      {item && index >= 0 && (
        <motion.div
          key="ql"
          className="fixed inset-0 z-[70] flex flex-col"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.18 }}
          role="dialog"
          aria-label={`Quick Look: ${item.name}`}
        >
          <div className="absolute inset-0 bg-ink/40 backdrop-blur-xl dark:bg-black/60" onClick={onClose} />
          <motion.div
            className="relative m-4 flex min-h-0 flex-1 flex-col overflow-hidden rounded-[var(--radius-xl)] bg-surface shadow-lg md:m-8"
            initial={{ scale: 0.96, y: 10 }}
            animate={{ scale: 1, y: 0 }}
            exit={{ scale: 0.97, y: 6 }}
            transition={{ type: "spring", stiffness: 420, damping: 36, mass: 0.9 }}
          >
            <header className="flex h-12 shrink-0 items-center gap-2 px-3 glass hairline-b">
              <button className="tb" onClick={onClose} aria-label="Close">
                <X size={16} />
              </button>
              <div className="ml-1 flex items-center gap-1">
                <button className="tb" onClick={() => onStep(-1)} disabled={pos <= 0} aria-label="Previous">
                  <ChevronLeft size={16} />
                </button>
                <button className="tb" onClick={() => onStep(1)} disabled={pos >= files.length - 1} aria-label="Next">
                  <ChevronRight size={16} />
                </button>
              </div>
              <div className="mx-auto flex min-w-0 items-center gap-2 text-sm">
                <FileIcon item={item} source={source} size={18} thumbs={false} />
                <span className="truncate font-medium text-ink">{item.name}</span>
                <span className="hidden text-ink-3 sm:inline tnum">
                  {formatBytes(item.size)} · {formatDate(item.modified)}
                </span>
                {files.length > 1 && (
                  <span className="hidden text-ink-3 sm:inline tnum">
                    · {pos + 1} of {files.length}
                  </span>
                )}
              </div>
              <a className="tb" href={rawUrl(source, item.path, { inline: true })} target="_blank" rel="noreferrer" aria-label="Open in new tab">
                <ExternalLink size={15} />
              </a>
              <a className="tb" href={rawUrl(source, item.path, { download: true })} aria-label="Download">
                <Download size={15} />
              </a>
            </header>
            <div className="relative min-h-0 flex-1 bg-app">
              <Content key={item.path} item={item} source={source} />
            </div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}

function Content({ item, source }: { item: Item; source: string }) {
  const mode = previewMode(item);
  const [loaded, setLoaded] = useState(false);
  const [text, setText] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    if (mode !== "text" && mode !== "markdown") return;
    let alive = true;
    api
      .text(source, item.path)
      .then((t) => alive && setText(t))
      .catch((e: Error) => alive && setErr(e.message));
    return () => {
      alive = false;
    };
  }, [item.path, mode, source]);

  const html = useMemo(() => {
    if (mode !== "markdown" || text === null) return "";
    return renderMarkdown(text);
  }, [mode, text]);

  if (mode === "image") {
    const src = browserRendersImage(item) ? rawUrl(source, item.path, { inline: true }) : previewUrl(source, item.path, 1024);
    return (
      <div className="flex h-full items-center justify-center p-6">
        {!loaded && <Spinner size={22} className="absolute text-ink-3" />}
        <img
          src={src}
          alt={item.name}
          onLoad={() => setLoaded(true)}
          className="max-h-full max-w-full rounded-[var(--radius-sm)] object-contain shadow-md transition-opacity duration-300"
          style={{ opacity: loaded ? 1 : 0 }}
          draggable={false}
        />
      </div>
    );
  }
  if (mode === "video") {
    return (
      <div className="flex h-full items-center justify-center bg-black p-0">
        <video src={rawUrl(source, item.path, { inline: true })} controls autoPlay className="max-h-full max-w-full outline-none" />
      </div>
    );
  }
  if (mode === "audio") {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-8 p-6">
        <div className="flex h-44 w-44 items-center justify-center rounded-[var(--radius-xl)] bg-surface-3 text-ink-3 shadow-md">
          <Music size={64} strokeWidth={1.25} />
        </div>
        <audio src={rawUrl(source, item.path, { inline: true })} controls autoPlay className="w-full max-w-md" />
      </div>
    );
  }
  if (mode === "pdf") {
    return <iframe title={item.name} src={rawUrl(source, item.path, { inline: true })} className="h-full w-full border-0 bg-surface" />;
  }
  if (mode === "markdown") {
    if (err) return <Unavailable item={item} source={source} message={err} />;
    if (text === null) return <Loading />;
    return (
      <div className="h-full overflow-auto px-8 py-8 scroll-quiet selectable">
        <article className="prose-foldstow mx-auto" dangerouslySetInnerHTML={{ __html: html }} />
      </div>
    );
  }
  if (mode === "text") {
    if (err) return <Unavailable item={item} source={source} message={err} />;
    if (text === null) return <Loading />;
    const lines = text.split("\n");
    return (
      <div className="h-full overflow-auto scroll-quiet selectable">
        <pre className="min-w-full p-0 font-mono text-[12.5px] leading-[20px] text-ink">
          {lines.map((l, i) => (
            <div key={i} className="flex hover:bg-surface-2">
              <span className="sticky left-0 w-14 shrink-0 bg-app pr-4 text-right text-ink-4 select-none tnum">{i + 1}</span>
              <span className="whitespace-pre pr-6">{l}</span>
            </div>
          ))}
        </pre>
      </div>
    );
  }
  return <Unavailable item={item} source={source} />;
}

function Loading() {
  return (
    <div className="flex h-full items-center justify-center text-ink-3">
      <Spinner size={22} />
    </div>
  );
}

function Unavailable({ item, source, message }: { item: Item; source: string; message?: string }) {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-4 p-6 text-center">
      <FileIcon item={item} source={source} size={160} thumbs={false} />
      <div>
        <div className="text-base font-semibold tracking-tight text-ink">{item.name}</div>
        <div className="mt-1 text-sm text-ink-2">
          {message ?? `No preview for ${describe(item).toLowerCase()} files yet.`} {formatBytes(item.size)}
        </div>
      </div>
      <a className="btn btn-primary" href={rawUrl(source, item.path, { download: true })}>
        <Download size={14} /> Download
      </a>
      <div className="mt-6 text-xs text-ink-3">
        <Kbd>Space</Kbd> to close · <Kbd>←</Kbd> <Kbd>→</Kbd> to browse
      </div>
    </div>
  );
}
