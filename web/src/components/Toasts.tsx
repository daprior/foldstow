import { AnimatePresence, motion } from "motion/react";
import { AlertCircle, CheckCircle2, Info, X } from "lucide-react";
import { useToasts } from "@/store/toasts";

export function Toasts() {
  const { toasts, dismiss } = useToasts();
  return (
    <div className="pointer-events-none fixed top-3 left-1/2 z-[100] flex -translate-x-1/2 flex-col items-center gap-2">
      <AnimatePresence initial={false}>
        {toasts.map((t) => (
          <motion.div
            key={t.id}
            layout
            initial={{ opacity: 0, y: -12, scale: 0.96 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -8, scale: 0.96 }}
            transition={{ type: "spring", stiffness: 500, damping: 36, mass: 0.8 }}
            className="pointer-events-auto flex max-w-[420px] items-start gap-2.5 rounded-[var(--radius-md)] bg-surface py-2.5 pr-2 pl-3 text-sm shadow-pop"
            role="status"
          >
            <span className="mt-0.5 shrink-0">
              {t.kind === "error" ? (
                <AlertCircle size={16} className="text-danger" />
              ) : t.kind === "success" ? (
                <CheckCircle2 size={16} className="text-success" />
              ) : (
                <Info size={16} className="text-accent" />
              )}
            </span>
            <div className="min-w-0 flex-1">
              <div className="font-medium text-ink">{t.title}</div>
              {t.description && <div className="mt-0.5 text-ink-2 break-words">{t.description}</div>}
              {t.action && (
                <button
                  className="mt-1.5 text-accent hover:underline"
                  onClick={() => {
                    t.action!.onClick();
                    dismiss(t.id);
                  }}
                >
                  {t.action.label}
                </button>
              )}
            </div>
            <button className="tb -mr-0.5 h-6 min-w-6" onClick={() => dismiss(t.id)} aria-label="Dismiss">
              <X size={14} />
            </button>
          </motion.div>
        ))}
      </AnimatePresence>
    </div>
  );
}
