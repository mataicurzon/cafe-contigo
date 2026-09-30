import { useState } from 'react'

export function MenuPhoto({ src, alt, className }: { src: string | null; alt: string; className: string }) {
  const [failed, setFailed] = useState(false)
  if (!src || failed) return <div className={`${className} menu-photo-fallback`} role="img" aria-label={src ? `${alt} photo unavailable` : `${alt} has no photo`}>{src ? 'Photo unavailable' : 'No photo'}</div>
  return <img className={className} src={src} alt={alt} loading="lazy" onError={() => setFailed(true)} />
}
