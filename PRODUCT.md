# Foldstow

## What it is
A self-hosted web file browser you run on your own server (Docker or a single binary) to browse, preview, organize, upload and share the files on it. Built from scratch; it shares no code with other file browsers.

## Mechanism
One binary serves your folders as "sources" and gives them a Finder-grade interface in the browser: icon, list and column views, Quick Look previews on the space bar, keyboard-first navigation, drag and drop, and sharing links. Nothing to install on the client; it feels like a native desktop app.

## Audience and scene
Self-hosters and home-lab owners (the r/selfhosted crowd), many of them Mac users who already run Tailscale, Docker Compose, Plex or Immich. They open Foldstow on a laptop at home or on a phone on the go, usually to find one file quickly, move things around after a download, or send a link to someone. Sessions are short and frequent. Mostly late-night desks: dark is the default, light is fully supported.

## Brand commitments
- Apple-calibre finish: calm, precise, content-first. Feels at home next to Finder and Files.app without using any Apple-owned asset (no SF Pro, SF Symbols, Apple icons).
- Familiar desktop affordances done properly: multi-select, right-click, keyboard shortcuts, column view.
- Restrained color. One accent carries selection and primary actions. Neutrals are slightly cool.
- No visual noise: no decorative glass, gradients or motion. Motion conveys state only.
- Works on a phone (PWA), but the desktop is the primary scene.

## Success
A category-fluent user trusts it on first open and never reaches for their old file browser again. Someone seeing a demo says "that's the nicest self-hosted file browser I've seen" within the first minute.

## What must remain true
- Zero-config `docker compose up` with one files mount and one data mount.
- Fast with 50,000 files in one folder.
- Works without JavaScript frameworks on the server side: everything is embedded in the binary.

## Language
English UI first; Danish is the first planned translation.

## Interaction conventions
Enter opens items (web convention); rename lives on F2, the context menu and the info panel.
