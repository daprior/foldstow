import { useEffect, useRef, useState } from "react";
import { clsx } from "clsx";
import type { Item } from "@/lib/types";
import { splitName } from "@/lib/format";

/** An input that replaces the file name in place; selects the base name like Finder. */
export function InlineRename({
  item,
  onCommit,
  onCancel,
  className,
  center,
}: {
  item: Item;
  onCommit: (name: string) => void;
  onCancel: () => void;
  className?: string;
  center?: boolean;
}) {
  const [value, setValue] = useState(item.name);
  const ref = useRef<HTMLInputElement>(null);
  const done = useRef(false);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.focus();
    const { base } = splitName(item.name);
    el.setSelectionRange(0, item.isDir ? item.name.length : base.length);
  }, [item]);

  const commit = () => {
    if (done.current) return;
    done.current = true;
    const v = value.trim();
    if (!v || v === item.name) onCancel();
    else onCommit(v);
  };

  return (
    <input
      ref={ref}
      value={value}
      onChange={(e) => setValue(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Enter") commit();
        if (e.key === "Escape") {
          done.current = true;
          onCancel();
        }
      }}
      onMouseDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
      spellCheck={false}
      className={clsx(
        "h-[22px] rounded-[4px] bg-surface px-1.5 text-sm text-ink outline-none",
        center && "text-center",
        className,
      )}
      style={{ boxShadow: "0 0 0 1px var(--accent), 0 0 0 4px var(--accent-ring)" }}
    />
  );
}
