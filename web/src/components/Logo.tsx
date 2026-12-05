/** Foldstow mark: a rounded tile with a stowed box, drawn with the accent. */
export function Logo({ size = 28, className }: { size?: number; className?: string }) {
  return (
    <svg width={size} height={size} viewBox="0 0 64 64" className={className} aria-hidden="true">
      <defs>
        <linearGradient id="foldstow-tile" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="var(--accent-hover)" />
          <stop offset="1" stopColor="var(--accent)" />
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="15" fill="url(#foldstow-tile)" />
      <rect x="2.5" y="2.5" width="59" height="59" rx="14.5" fill="none" stroke="white" strokeOpacity="0.18" />
      {/* box lid */}
      <path d="M16 24.5 L32 16 L48 24.5 L32 33 Z" fill="white" fillOpacity="0.95" />
      {/* box left face */}
      <path d="M16 24.5 L32 33 L32 48 L16 39.5 Z" fill="white" fillOpacity="0.62" />
      {/* box right face */}
      <path d="M48 24.5 L32 33 L32 48 L48 39.5 Z" fill="white" fillOpacity="0.8" />
    </svg>
  );
}
