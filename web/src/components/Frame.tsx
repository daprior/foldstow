import { useEffect, type ReactNode } from "react";
import { useLocation } from "react-router";
import { AnimatePresence, motion } from "motion/react";
import { clsx } from "clsx";
import { usePrefs } from "@/store/prefs";
import { useUI } from "@/store/ui";
import { useNarrow } from "@/hooks/useMedia";

/**
 * The window: sidebar on the ground, content on the raised sheet, optional inspector.
 * On narrow screens the sidebar is a drawer and the inspector slides over the sheet.
 */
export function Frame({ sidebar, children, inspector, onCloseInspector }: { sidebar: ReactNode; children: ReactNode; inspector?: ReactNode; onCloseInspector?: () => void }) {
  const narrow = useNarrow();
  const sidebarOpen = usePrefs((s) => s.sidebarOpen);
  const { navOpen, setNavOpen } = useUI();
  const location = useLocation();

  // Close the drawer whenever the location changes.
  useEffect(() => setNavOpen(false), [location.pathname, setNavOpen]);

  return (
    <div className="flex h-full overflow-hidden bg-app">
      {narrow ? (
        <AnimatePresence>
          {navOpen && (
            <>
              <motion.div key="nav-scrim" className="fixed inset-0 z-[60] bg-black/50" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.18 }} onClick={() => setNavOpen(false)} />
              <motion.div
                key="nav"
                className="fixed inset-y-0 left-0 z-[61] w-[232px] shadow-lg"
                initial={{ x: -250 }}
                animate={{ x: 0 }}
                exit={{ x: -250 }}
                transition={{ type: "spring", stiffness: 420, damping: 40 }}
              >
                {sidebar}
              </motion.div>
            </>
          )}
        </AnimatePresence>
      ) : (
        <div className={clsx("shrink-0 overflow-hidden transition-[width,opacity] duration-200", sidebarOpen ? "w-[232px] opacity-100" : "w-0 opacity-0")} style={{ transitionTimingFunction: "var(--ease-out)" }}>
          {sidebar}
        </div>
      )}

      {children}

      {inspector &&
        (narrow ? (
          <>
            <div className="fixed inset-0 z-[60] bg-black/50" onClick={onCloseInspector} style={{ animation: "fade-in 160ms var(--ease-out)" }} />
            <div className="fixed inset-y-0 right-0 z-[61] flex w-[300px] max-w-[88vw] shadow-lg [&>aside]:w-full" style={{ animation: "pop-in 220ms var(--ease-out)" }}>
              {inspector}
            </div>
          </>
        ) : (
          inspector
        ))}
    </div>
  );
}

/** Classes for the content sheet: inset with corners on desktop, edge to edge on phones. */
export const sheetClass = "sheet relative my-2 mr-2 flex min-w-0 flex-1 flex-col max-md:m-0 max-md:rounded-none";
