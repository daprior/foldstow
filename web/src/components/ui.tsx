import { forwardRef, type ReactNode } from "react";
import { Tooltip as RTooltip, Dialog as RDialog } from "radix-ui";
import { clsx } from "clsx";

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd
      className={clsx(
        "inline-flex h-5 min-w-5 items-center justify-center rounded-[4px] bg-surface-3 px-1 font-sans text-[11px] text-ink-2 tnum",
        className,
      )}
      style={{ boxShadow: "inset 0 -1px 0 var(--line-strong)" }}
    >
      {children}
    </kbd>
  );
}

export function Tip({ label, shortcut, children, side = "bottom" }: { label: string; shortcut?: string; children: ReactNode; side?: "top" | "bottom" | "left" | "right" }) {
  return (
    <RTooltip.Root>
      <RTooltip.Trigger asChild>{children}</RTooltip.Trigger>
      <RTooltip.Portal>
        <RTooltip.Content
          side={side}
          sideOffset={6}
          className="z-[90] flex items-center gap-2 rounded-[var(--radius-sm)] bg-ink px-2 py-1 text-xs text-app shadow-md"
          style={{ animation: "fade-in 120ms var(--ease-out)" }}
        >
          {label}
          {shortcut && <span className="text-app/60 tnum">{shortcut}</span>}
        </RTooltip.Content>
      </RTooltip.Portal>
    </RTooltip.Root>
  );
}

export const IconButton = forwardRef<
  HTMLButtonElement,
  React.ButtonHTMLAttributes<HTMLButtonElement> & { label: string; shortcut?: string; active?: boolean; tipSide?: "top" | "bottom" | "left" | "right" }
>(function IconButton({ label, shortcut, active, className, tipSide, ...rest }, ref) {
  return (
    <Tip label={label} shortcut={shortcut} side={tipSide}>
      <button ref={ref} type="button" aria-label={label} data-active={active ? "true" : undefined} className={clsx("tb", className)} {...rest} />
    </Tip>
  );
});

export function Spinner({ size = 16, className }: { size?: number; className?: string }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" className={clsx("animate-spin", className)} aria-hidden="true">
      <circle cx="12" cy="12" r="9" stroke="currentColor" strokeOpacity="0.2" strokeWidth="2.5" fill="none" />
      <path d="M21 12a9 9 0 0 0-9-9" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" fill="none" />
    </svg>
  );
}

/** A centered sheet dialog in the app's vocabulary. */
export function Sheet({
  open,
  onOpenChange,
  title,
  description,
  children,
  width = 420,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  title: string;
  description?: ReactNode;
  children: ReactNode;
  width?: number;
}) {
  return (
    <RDialog.Root open={open} onOpenChange={onOpenChange}>
      <RDialog.Portal>
        <RDialog.Overlay className="fixed inset-0 z-[80] bg-ink/20 dark:bg-black/50" style={{ animation: "fade-in 160ms var(--ease-out)" }} />
        <RDialog.Content
          className="fixed top-1/2 left-1/2 z-[81] -translate-x-1/2 -translate-y-1/2 rounded-[var(--radius-lg)] bg-surface p-5 shadow-lg outline-none"
          style={{ width: `min(${width}px, calc(100vw - 32px))`, animation: "pop-in 220ms var(--ease-out)" }}
        >
          <RDialog.Title className="text-base font-semibold tracking-tight text-ink">{title}</RDialog.Title>
          {description ? (
            <RDialog.Description className="mt-1 text-sm text-ink-2">{description}</RDialog.Description>
          ) : (
            <RDialog.Description className="sr-only">{title}</RDialog.Description>
          )}
          <div className="mt-4">{children}</div>
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}
