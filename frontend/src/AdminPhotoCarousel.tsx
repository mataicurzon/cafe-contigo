import { useEffect, useState } from 'react'
import { Button } from '@heroui/react'
import { useQuery } from '@tanstack/react-query'
import { api, errorMessage, isUnauthorized, type SessionPhoto, type SessionState } from './api'
import './AdminPhotoCarousel.css'

const carouselPageSize = 12
const emptyPhotos: SessionPhoto[] = []

export function AdminPhotoCarousel({ sessionID, sessionState }: { sessionID: string; sessionState: SessionState }) {
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const [selection, setSelection] = useState<{ id: string; newestID: string } | null>(null)
  const [failedPreviews, setFailedPreviews] = useState<Set<string>>(() => new Set())
  const feed = useQuery({
    queryKey: ['admin', 'photos', sessionID, 'visible', carouselPageSize],
    queryFn: () => api.listAdminPhotos(sessionID, { limit: carouselPageSize, visibleOnly: true }),
    retry: false,
    refetchInterval: visible ? 5000 : false,
    refetchIntervalInBackground: false,
  })
  const { refetch } = feed
  const photos = feed.data?.items ?? emptyPhotos
  const newestID = photos[0]?.assetID ?? null
  const photoIDs = photos.map((photo) => photo.assetID).join('|')
  const selectedID = selection?.newestID === newestID ? selection.id : newestID
  const currentIndex = Math.max(0, photos.findIndex((photo) => photo.assetID === selectedID))
  const current = photos[currentIndex]

  useEffect(() => {
    const onVisibilityChange = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      if (nowVisible) void refetch()
    }
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () => document.removeEventListener('visibilitychange', onVisibilityChange)
  }, [refetch])

  useEffect(() => {
    if (!visible || !photoIDs) return
    const ids = photoIDs.split('|')
    if (ids.length < 2) return
    const firstID = ids[0]
    const timer = window.setInterval(() => {
      setSelection((prior) => {
        const activeID = prior?.newestID === firstID ? prior.id : firstID
        const index = Math.max(0, ids.indexOf(activeID))
        return { id: ids[(index + 1) % ids.length], newestID: firstID }
      })
    }, 7000)
    return () => window.clearInterval(timer)
  }, [visible, photoIDs])

  function move(direction: -1 | 1) {
    setSelection({ id: photos[(currentIndex + direction + photos.length) % photos.length].assetID, newestID: newestID! })
  }

  return <section className="admin-photo-carousel" aria-labelledby="photo-carousel-title">
    <div className="admin-photo-carousel-heading"><div><p className="eyebrow">Around the cafe</p><h2 id="photo-carousel-title">Live challenge photos</h2><p>New shared photos appear automatically while this tab is visible.</p></div><Button variant="secondary" size="sm" onPress={() => void refetch()} isDisabled={feed.isFetching}>{feed.isFetching ? 'Refreshing…' : 'Refresh'}</Button></div>
    {sessionState === 'CLOSED' && <p className="admin-photo-carousel-note">This session is closed. Shared photos remain available to view.</p>}
    {feed.isPending ? <div className="admin-photo-carousel-state" role="status">Loading photos…</div> : feed.isError && !feed.data ? <div className="admin-photo-carousel-state" role="alert">{isUnauthorized(feed.error) ? 'Returning to sign in…' : `Couldn’t load photos: ${errorMessage(feed.error)}`}</div> : <>
      {feed.isError && !isUnauthorized(feed.error) && <p className="admin-photo-carousel-note" role="alert">Couldn’t refresh photos: {errorMessage(feed.error)}</p>}
      {!current ? <div className="admin-photo-carousel-state"><span aria-hidden="true">✦</span><p>No shared challenge photos yet.</p><small>Photos will appear when guests complete photo challenges.</small></div> : <>
        <div className="admin-photo-carousel-frame">
          {failedPreviews.has(current.assetID) ? <div className="admin-photo-carousel-broken"><span role="img" aria-label={`${current.challengeTitle} photo unavailable`}>Photo unavailable</span><Button variant="secondary" size="sm" onPress={() => setFailedPreviews((prior) => { const next = new Set(prior); next.delete(current.assetID); return next })}>Retry image</Button></div> : <img key={current.assetID} src={current.previewURL} alt={`${current.challengeTitle} by ${current.uploadedBy}`} onError={() => setFailedPreviews((prior) => new Set(prior).add(current.assetID))} />}
        </div>
        <div className="admin-photo-carousel-caption"><div><strong>{current.challengeTitle}</strong><span>By {current.uploadedBy} · <time dateTime={current.createdAt}>{new Date(current.createdAt).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}</time></span></div><span>{currentIndex + 1} of {photos.length}</span></div>
        {photos.length > 1 && <div className="admin-photo-carousel-controls"><Button variant="secondary" size="sm" onPress={() => move(-1)} aria-label="Previous photo">← Previous</Button><div className="admin-photo-carousel-dots" aria-label="Choose photo">{photos.map((photo, index) => <button key={photo.assetID} type="button" className={index === currentIndex ? 'is-current' : ''} aria-label={`Show photo ${index + 1}`} aria-current={index === currentIndex ? 'true' : undefined} onClick={() => setSelection({ id: photo.assetID, newestID: newestID! })} />)}</div><Button variant="secondary" size="sm" onPress={() => move(1)} aria-label="Next photo">Next →</Button></div>}
      </>}
    </>}
  </section>
}
