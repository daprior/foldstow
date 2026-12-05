import type { ReactNode } from "react";
import { FolderOpen, SearchX, WifiOff, FolderPlus, Upload } from "lucide-react";

export function EmptyFolder({ onUpload, onNewFolder, readOnly }: { onUpload?: () => void; onNewFolder?: () => void; readOnly?: boolean }) {
  return (
    <Empty
      icon={<FolderOpen size={40} strokeWidth={1.25} />}
      title="This folder is empty"
      body={readOnly ? "This source is read-only." : "Drop files anywhere in this window to upload them."}
    >
      {!readOnly && (
        <div className="mt-4 flex gap-2">
          <button className="btn btn-secondary" onClick={onUpload}>
            <Upload size={14} /> Upload files
          </button>
          <button className="btn btn-ghost" onClick={onNewFolder}>
            <FolderPlus size={14} /> New folder
          </button>
        </div>
      )}
    </Empty>
  );
}

export function NoResults({ query }: { query: string }) {
  return <Empty icon={<SearchX size={40} strokeWidth={1.25} />} title={`No results for “${query}”`} body="Try fewer letters, or search from a parent folder." />;
}

export function LoadError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <Empty icon={<WifiOff size={40} strokeWidth={1.25} />} title="Couldn't load this folder" body={message}>
      <button className="btn btn-secondary mt-4" onClick={onRetry}>
        Try again
      </button>
    </Empty>
  );
}

export function Empty({ icon, title, body, children }: { icon: ReactNode; title: string; body?: string; children?: ReactNode }) {
  return (
    <div className="flex h-full min-h-[280px] flex-col items-center justify-center px-6 text-center" style={{ animation: "fade-in 240ms var(--ease-out)" }}>
      <div className="text-ink-4">{icon}</div>
      <div className="mt-3 text-base font-semibold tracking-tight text-ink">{title}</div>
      {body && <div className="mt-1 max-w-[36ch] text-sm text-ink-2">{body}</div>}
      {children}
    </div>
  );
}
