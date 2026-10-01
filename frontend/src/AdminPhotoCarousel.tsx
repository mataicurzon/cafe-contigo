import { useEffect, useState, type CSSProperties } from 'react'
import { Button } from '@heroui/react'
import { useQuery } from '@tanstack/react-query'
import { api, errorMessage, isUnauthorized, type SessionPhoto, type SessionState } from './api'
import './AdminPhotoCarousel.css'

const carouselPageSize = 12
const emptyPhotos: SessionPhoto[] = []

export function AdminPhotoCarousel({ sessionID, sessionState }: { sessionID: string; sessionState: SessionState }) {
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const [paused, setPaused] = useState(false)
  const [failedPreviews, setFailedPreviews] = useState<Set<string>>(() => new Set())
  const feed = useQuery({
    queryKey: ['admin', 'photos', sessionID, 'visible', carouselPageSize],
    queryFn: async () => {
      const items: SessionPhoto[] = []
      const seenCursors = new Set<string>()
      let cursor: string | undefined
      do {
        const page = await api.listAdminPhotos(sessionID, { limit: carouselPageSize, visibleOnly: true, cursor })
        items.push(...page.items)
        cursor = page.nextCursor ?? undefined
        if (cursor && seenCursors.has(cursor)) throw new Error('Photo feed returned a repeated page')
        if (cursor) seenCursors.add(cursor)
      } while (cursor)
      return { items: [...new Map(items.map((photo) => [photo.assetID, photo])).values()] }
    },
    retry: false,
    refetchInterval: visible ? 5000 : false,
    refetchIntervalInBackground: false,
  })
  const { refetch } = feed
  const photos = feed.data?.items ?? emptyPhotos
  const moving = photos.length >= 4

  useEffect(() => {
    const onVisibilityChange = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      if (nowVisible) void refetch()
    }
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () => document.removeEventListener('visibilitychange', onVisibilityChange)
  }, [refetch])

  function photoCard(photo: SessionPhoto) {
    return <figure key={photo.assetID} className="admin-photo-carousel-card">
      <div className="admin-photo-carousel-frame">
        {failedPreviews.has(photo.assetID) ? <div className="admin-photo-carousel-broken"><span role="img" aria-label={`${photo.challengeTitle} photo unavailable`}>Photo unavailable</span><Button variant="secondary" size="sm" onPress={() => setFailedPreviews((prior) => { const next = new Set(prior); next.delete(photo.assetID); return next })}>Retry image</Button></div> : <img src={photo.previewURL} alt={`${photo.challengeTitle} by ${photo.uploadedBy}`} onError={() => setFailedPreviews((prior) => new Set(prior).add(photo.assetID))} />}
      </div>
      <figcaption className="admin-photo-carousel-caption"><strong>{photo.challengeTitle}</strong><span>By {photo.uploadedBy} · <time dateTime={photo.createdAt}>{new Date(photo.createdAt).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}</time></span></figcaption>
    </figure>
  }

  return <section className="admin-photo-carousel" aria-labelledby="photo-carousel-title">
    <div className="admin-photo-carousel-heading"><div><p className="eyebrow">Around the cafe</p><h2 id="photo-carousel-title">Live challenge photos</h2><p>New shared photos appear automatically while this tab is visible.</p></div><Button variant="secondary" size="sm" onPress={() => void refetch()} isDisabled={feed.isFetching}>{feed.isFetching ? 'Refreshing…' : 'Refresh'}</Button></div>
    {sessionState === 'CLOSED' && <p className="admin-photo-carousel-note">This session is closed. Shared photos remain available to view.</p>}
    {feed.isPending ? <div className="admin-photo-carousel-state" role="status">Loading photos…</div> : feed.isError && !feed.data ? <div className="admin-photo-carousel-state" role="alert">{isUnauthorized(feed.error) ? 'Returning to sign in…' : `Couldn’t load photos: ${errorMessage(feed.error)}`}</div> : <>
      {feed.isError && !isUnauthorized(feed.error) && <p className="admin-photo-carousel-note" role="alert">Couldn’t refresh photos: {errorMessage(feed.error)}</p>}
      {!photos.length ? <div className="admin-photo-carousel-state"><span aria-hidden="true">✦</span><p>No shared challenge photos yet.</p><small>Photos will appear when guests complete photo challenges.</small></div> : <>
        <div className={`admin-photo-carousel-viewport${moving ? ' is-moving' : ''}`} tabIndex={moving ? 0 : undefined} role="region" aria-label="Shared challenge photos">
          <div className="admin-photo-carousel-track" data-paused={paused || !visible} style={{ '--carousel-duration': `${photos.length * 18}s` } as CSSProperties}>
            <div className="admin-photo-carousel-group">{photos.map(photoCard)}</div>
            {moving && <div className="admin-photo-carousel-group admin-photo-carousel-copy" aria-hidden="true" inert>{photos.map(photoCard)}</div>}
          </div>
        </div>
        <div className="admin-photo-carousel-controls"><span>{photos.length} shared {photos.length === 1 ? 'photo' : 'photos'}</span>{moving && <Button variant="secondary" size="sm" onPress={() => setPaused((prior) => !prior)}>{paused ? 'Resume carousel' : 'Pause carousel'}</Button>}</div>
      </>}
    </>}
  </section>
}
