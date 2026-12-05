# Foldstow design system

Mode: Operate. The interface is a tool; it should disappear into the task and feel at home next to Finder and Files.app without borrowing any Apple asset. Written from the built UI in `web/src`.

## Principles
- Content first. Chrome is quiet, neutral and thin; files, thumbnails and names carry the color.
- Earned familiarity. Standard desktop affordances (sidebar, breadcrumb, segmented view switcher, context menu, inspector, Quick Look) done precisely, never reinvented for flavor.
- One accent. Foldstow blue marks selection, primary actions and the current state. Nothing else is blue.
- Motion conveys state. Spring easing on things that move, 150–250 ms on routine changes, no page-load choreography.
- Dark first. Foldstow opens in a near-black, Linear/Apple-like theme; light is a fully supported alternative. Both are tuned by hand, not inverted.
- The content is a raised sheet. The window ground holds the sidebar and inspector; the files live on an inset, hairline-bordered sheet with 12 px corners.

## Tokens (`web/src/styles/app.css`)
Semantic CSS variables on `:root` and `.dark`, mapped to Tailwind via `@theme inline`.

| Role | Light | Dark (default) |
|---|---|---|
| `--app` / `--panel` window ground, sidebar, inspector | oklch 96.4% cool | oklch 13.2% (near-black, hue 268) |
| `--surface` content sheet | 100% | 16.2% |
| `--surface-2` / `-3` hover, tracks | 98.2% / 94.5% | 18.6% / 21.5% |
| `--ink` … `--ink-4` text ramp | 21% → 78% | 96% → 40% |
| `--line` / `--line-strong` hairlines | ink at 9% / 15% alpha | white at 7.5% / 13% alpha |
| `--accent` Foldstow blue | oklch(53% 0.205 262) | oklch(64% 0.165 264) |
| `--accent-selection` | accent at 13% | accent at 24% |
| `--doc-a/b/fold/stroke` document pages | paper white | light paper (pages stay light, like Finder) |
| `--danger` / `--success` / `--warning` | hue 25 / 150 / 70 | brighter variants |
| `--folder-a/b/tab` | the folder icon's two-tone blue | slightly deeper |

Neutrals carry a hint of hue 250–262 so grays read cool, never muddy. All colors are OKLCH.

Radii: 5 / 7 / 10 / 14 / 20 px (`--radius-xs` … `--radius-xl`). Controls use `sm`, panels and menus `md`, sheets `lg`, Quick Look `xl`.

Shadows: always offset plus soft blur, in two layers (`--shadow-sm/md/lg`). Menus and popovers use `--shadow-pop`, which adds a 1 px hairline ring.

Easing: `--ease-out` (cubic-bezier 0.16, 1, 0.3, 1) for CSS; `--ease-spring` (a `linear()` spring) for the segmented control thumb; `motion` springs (stiffness 420–500, damping 30–36) for overlays, toasts and the upload tray.

## Typography
System stack (`-apple-system, BlinkMacSystemFont, "SF Pro Text", system-ui, "Segoe UI", Roboto, …`). One family for everything; weight and size carry hierarchy.

| Step | Size / line | Use |
|---|---|---|
| 2xs | 10.5 / 14 | section labels (uppercase, +0.02em), status bar, path captions |
| xs | 11.5 / 15 | icon labels, column metadata, kbd |
| sm | 13 / 18 | default UI text, list rows, menus |
| base | 14 / 20 | palette input, markdown body |
| lg | 16 / 22 | inspector title, dialog titles |
| xl / 2xl | 20 / 26 / 32 | markdown headings only |

Numbers that align (sizes, dates, counts) use `.tnum`. Headings and titles get `tracking-tight`.

## Layout
Three columns inside a 100% height shell: sidebar (232 px, on the ground) · content sheet (`.sheet`: `--surface`, 12 px radius, 8 px inset, hairline ring and soft depth) · inspector (264 px, on the ground, optional). The content column stacks a 48 px glass toolbar (real glass: content scrolls beneath it), the view, and a 24 px status bar.

Views: icon grid (tiles 112 / 140 / 184 px, virtualized rows), list (28 px rows, sticky sortable header, subtle zebra), columns (236 px columns with a preview column for a selected file). Icon view and list view are virtualized with `@tanstack/react-virtual`.

## Components
- **Toolbar buttons** `.tb`: 28 px, ink-2 at rest, surface-3 on hover, scale 0.97 on press, `data-active` for pressed state.
- **Buttons** `.btn-primary / -secondary / -danger / -ghost`: 32 px, medium weight, no uppercase. In dark, secondary buttons are lit (white at 6%) rather than filled with a darker gray.
- **Segmented controls**: the selected thumb uses `.seg-thumb` (a lifted white chip in light, a lit translucent chip in dark).
- **Fields** `.field`: 32 px, hairline ring, accent ring on focus.
- **Menus** `.menu / .menu-item / .menu-hint / .menu-sep`: 90% surface with blur, pop shadow, highlighted item is accent on white, destructive items red. Radix ContextMenu and DropdownMenu.
- **Sheet** (`ui.tsx`): centered dialog with a short title and a plain-language description; used for New Folder, Rename fallback, Delete confirm, Shortcuts.
- **Selection**: icon view highlights the icon well (surface-3) and the label pill (accent); list rows fill with accent; column rows likewise. Marquee uses `--accent-selection` with an accent ring.
- **File icons** (`FileIcon.tsx`): authored SVG. Folders are a two-tone blue with a back tab. Documents are a white page with a folded corner, a Lucide glyph in the kind's hue and an uppercase extension label from 56 px up. Images show real thumbnails (server-generated, lazy, fade in). Below 28 px, kinds fall back to a tinted Lucide glyph; icons are always Lucide at 1.75 stroke.
- **Kind hues**: image 350, video 300, audio 45, pdf 25, document 255, spreadsheet 150, presentation 60, archive 75 (low chroma), code 285, text/markdown/font/disk near-neutral, app 262.
- **Empty, loading, error**: `EmptyState.tsx` (icon, title, one sentence, optional actions); skeleton shimmer for loading, never a centered spinner over content.
- **Toasts**: top-center, spring in, 4 s (7 s for errors), title plus plain-language description that names the recovery.
- **Upload tray**: bottom-right card with overall progress bar, expandable list, cancel/retry; auto-dismisses a fully successful batch.

## Browser surfaces
Scrollbars are thin, palette-tinted and quiet until hover (`.scroll-quiet`). Text selection uses the accent at low alpha. Focus rings are the accent ring at 2 px, only on `:focus-visible`. Body text is not selectable (app-like); file names in the inspector and preview content are.

## Copy
Short, concrete, no jargon. Controls name their action ("Create", "Rename", "Delete 3 items"). Errors say what failed and how to recover ("Name already taken: “x” already exists here."). English first; Danish follows.

## Do not
- Add a second accent or colored section headers.
- Use glass where nothing scrolls underneath.
- Animate anything that is not a state change.
- Replace the system font stack with a display face.
- Use emoji or Unicode glyphs as icons.
