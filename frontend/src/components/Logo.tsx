export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 64 64" className={className} aria-label="aspectraOS">
      <defs>
        <linearGradient id="lg-a" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#a78bfa" />
          <stop offset="1" stopColor="#38bdf8" />
        </linearGradient>
      </defs>
      <rect width="64" height="64" rx="18" fill="#0b0d12" />
      <path d="M32 12 50 50H40.5L32 31.5 23.5 50H14z" fill="url(#lg-a)" />
      <circle cx="32" cy="45" r="3.5" fill="#fff" />
    </svg>
  )
}
