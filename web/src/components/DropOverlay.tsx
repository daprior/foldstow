import { AnimatePresence, motion } from "motion/react";
import { Upload } from "lucide-react";

export function DropOverlay({ active, folderName }: { active: boolean; folderName: string }) {
  return (
    <AnimatePresence>
      {active && (
        <motion.div
          className="pointer-events-none absolute inset-2 z-30 flex items-center justify-center rounded-[var(--radius-lg)]"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.15 }}
          style={{ background: "var(--accent-selection)", boxShadow: "inset 0 0 0 2px var(--accent)" }}
        >
          <motion.div
            initial={{ scale: 0.94, y: 6 }}
            animate={{ scale: 1, y: 0 }}
            transition={{ type: "spring", stiffness: 420, damping: 30 }}
            className="flex items-center gap-3 rounded-[var(--radius-lg)] bg-surface px-5 py-4 shadow-lg"
          >
            <span className="flex h-10 w-10 items-center justify-center rounded-full bg-accent text-accent-ink">
              <Upload size={18} />
            </span>
            <div>
              <div className="text-sm font-semibold text-ink">Drop to upload</div>
              <div className="text-xs text-ink-2">into {folderName}</div>
            </div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
