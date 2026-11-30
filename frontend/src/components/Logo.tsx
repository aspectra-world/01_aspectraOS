import saturn from '../assets/saturn.png'

/** aspectraOS logo: the Saturn of the aspectra brand (same picture as the earlier aspectraOS). */
export function Logo({ className }: { className?: string }) {
  return <img src={saturn} alt="" aria-hidden="true" draggable={false} className={className} />
}
