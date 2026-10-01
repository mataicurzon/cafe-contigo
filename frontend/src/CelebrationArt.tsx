import type { CSSProperties } from 'react'

export function CelebrationArt() {
  return <div className="challenge-success-art" aria-hidden="true">
    <span className="challenge-success-check">✓</span>
    {Array.from({ length: 12 }, (_, index) => <span key={index} className="challenge-success-sparkle" style={{
      '--sparkle-angle': `${index * 30}deg`,
      '--sparkle-delay': `${(index % 4) * 90}ms`,
      '--sparkle-distance': `${index % 2 ? 88 : 112}px`,
    } as CSSProperties}>✦</span>)}
  </div>
}
