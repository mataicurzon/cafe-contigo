import { useEffect, useRef, useState } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { api, errorMessage, isUnauthorized, type SessionPhoto, type SessionState } from './api'
import { AdminLayout } from './AdminPages'
import { GuestShell } from './GuestDashboard'
import { readGuestSession } from './guestSession'
import './PhotoGallery.css'

const pageSize = 24
type Audience = 'admin' | 'participant'

function originalDownloadURL(photo: SessionPhoto) {
  return `${photo.contentURL}${photo.contentURL.includes('?') ? '&' : '?'}download=1`
}

function saveArchive(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  document.body.append(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 60_000)
}

function PhotoDetail({ photo, onClose, onModerate, busy }: { photo: SessionPhoto; onClose: () => void; onModerate?: (photo: SessionPhoto, action: 'hide' | 'restore' | 'delete') => void; busy: boolean }) {
  const dialog = useRef<HTMLElement>(null)
  const closeButton = useRef<HTMLButtonElement>(null)
  const [previewFailed, setPreviewFailed] = useState(false)
  useEffect(() => {
    const previousFocus = document.activeElement as HTMLElement | null
    closeButton.current?.focus()
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
      if (event.key !== 'Tab') return
      const controls = Array.from(dialog.current?.querySelectorAll<HTMLElement>('button, a[href]') ?? [])
      if (controls.length === 0) return
      const first = controls[0]
      const last = controls[controls.length - 1]
      if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => { document.removeEventListener('keydown', onKeyDown); previousFocus?.focus() }
  }, [onClose])
  return <div className="photo-detail-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose() }}>
    <section ref={dialog} className="photo-detail" role="dialog" aria-modal="true" aria-labelledby="photo-detail-title">
      <button ref={closeButton} type="button" className="photo-detail-close" onClick={onClose} aria-label="Close photo detail">×</button>
      {previewFailed ? <div className="photo-detail-missing">Preview unavailable. <button type="button" onClick={() => setPreviewFailed(false)}>Retry preview</button></div> : <img src={photo.previewURL} alt={`${photo.challengeTitle} by ${photo.uploadedBy}`} onError={() => setPreviewFailed(true)} />}
      <div className="photo-detail-copy"><p className="eyebrow">Challenge photo</p><h2 id="photo-detail-title">{photo.challengeTitle}</h2><p>Uploaded by {photo.uploadedBy} on <time dateTime={photo.createdAt}>{new Date(photo.createdAt).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}</time></p>{photo.hidden && <p className="photo-hidden-note">Hidden from guests</p>}<div className="photo-detail-actions"><a className="photo-gallery-primary" href={originalDownloadURL(photo)}>Download original</a>{onModerate && <><button type="button" className="photo-gallery-secondary" disabled={busy} onClick={() => onModerate(photo, photo.hidden ? 'restore' : 'hide')}>{photo.hidden ? 'Restore for guests' : 'Hide from guests'}</button><button type="button" className="photo-gallery-danger" disabled={busy} onClick={() => onModerate(photo, 'delete')}>Delete photo</button></>}</div></div>
    </section>
  </div>
}

export function PhotoGallery({ audience, sessionID, sessionName, sessionState }: { audience: Audience; sessionID: string; sessionName: string; sessionState: SessionState }) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [pageIndex, setPageIndex] = useState(0)
  const [selected, setSelected] = useState<Set<string>>(() => new Set())
  const [allSelected, setAllSelected] = useState(false)
  const [lastSelectedIndex, setLastSelectedIndex] = useState<number | null>(null)
  const [detail, setDetail] = useState<SessionPhoto | null>(null)
  const [failedPreviews, setFailedPreviews] = useState<Set<string>>(() => new Set())
  const [downloadError, setDownloadError] = useState('')
  const [downloading, setDownloading] = useState(false)
  const [moderatingID, setModeratingID] = useState<string | null>(null)
  const [moderationNotice, setModerationNotice] = useState('')
  const [moderationError, setModerationError] = useState('')
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const feed = useInfiniteQuery({
    queryKey: [audience, 'gallery', sessionID],
    initialPageParam: '' as string,
    queryFn: ({ pageParam }) => audience === 'admin'
      ? api.listAdminPhotos(sessionID, { limit: pageSize, cursor: pageParam || undefined })
      : api.listParticipantPhotos(sessionID, { limit: pageSize, cursor: pageParam || undefined }),
    getNextPageParam: (lastPage) => lastPage.nextCursor || undefined,
    retry: false,
    refetchInterval: audience === 'participant' && visible ? 10_000 : false,
    refetchIntervalInBackground: false,
  })
  const { refetch } = feed
  useEffect(() => {
    if (audience !== 'participant') return
    const onVisibilityChange = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      if (nowVisible) void refetch()
    }
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () => document.removeEventListener('visibilitychange', onVisibilityChange)
  }, [audience, refetch])
  useEffect(() => {
    if (audience === 'participant' && isUnauthorized(feed.error)) {
      const session = readGuestSession()
      if (session) void navigate({ to: '/s/$publicSlug', params: { publicSlug: session.publicSlug }, replace: true })
    }
  }, [audience, feed.error, navigate])
  const pages = feed.data?.pages ?? []
  const currentPage = pages[pageIndex]
  const photos = currentPage?.items ?? []
  const selectedPhoto = selected.size === 1 ? pages.flatMap((page) => page.items).find((photo) => selected.has(photo.assetID)) : null
  const selectionLabel = allSelected ? `All session photos selected (at least ${pages.reduce((count, page) => count + page.items.length, 0)} loaded)` : `${selected.size} ${selected.size === 1 ? 'photo' : 'photos'} selected`

  useEffect(() => {
    if (pages.length > 0 && pageIndex >= pages.length) setPageIndex(pages.length - 1)
  }, [pageIndex, pages.length])

  async function moderate(photo: SessionPhoto, action: 'hide' | 'restore' | 'delete') {
    if (audience !== 'admin' || moderatingID) return
    if (action === 'delete' && !window.confirm(`Delete ${photo.challengeTitle} by ${photo.uploadedBy}? The photo will be removed for everyone. Challenge credit and completion history stay in place.`)) return
    setModeratingID(photo.assetID)
    setModerationError('')
    setModerationNotice('')
    try {
      if (action === 'delete') {
        const result = await api.deleteAdminPhoto(sessionID, photo.assetID)
        setSelected((prior) => { const next = new Set(prior); next.delete(photo.assetID); return next })
        setDetail(null)
        setModerationNotice(result.cleanupPending ? 'Photo removed from access. File cleanup is pending; run the asset audit.' : 'Photo deleted. Challenge credit and completion history remain.')
      } else {
        const hidden = action === 'hide'
        await api.setAdminPhotoHidden(sessionID, photo.assetID, hidden)
        setDetail((current) => current?.assetID === photo.assetID ? { ...current, hidden } : current)
        setModerationNotice(hidden ? 'Photo hidden from guests and the live carousel.' : 'Photo restored for guests and the live carousel.')
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['admin', 'gallery', sessionID] }),
        queryClient.invalidateQueries({ queryKey: ['admin', 'photos', sessionID] }),
        queryClient.invalidateQueries({ queryKey: ['participant', 'gallery', sessionID] }),
      ])
    } catch (error) { setModerationError(errorMessage(error)) }
    finally { setModeratingID(null) }
  }

  function togglePhoto(photo: SessionPhoto, index: number, shiftKey: boolean) {
    if (allSelected) return
    const next = new Set(selected)
    if (shiftKey && lastSelectedIndex !== null) {
      const start = Math.min(index, lastSelectedIndex)
      const end = Math.max(index, lastSelectedIndex)
      photos.slice(start, end + 1).forEach((item) => next.add(item.assetID))
    } else if (next.has(photo.assetID)) next.delete(photo.assetID)
    else next.add(photo.assetID)
    setSelected(next)
    setLastSelectedIndex(index)
    setDownloadError('')
  }

  async function nextPage() {
    if (pageIndex + 1 < pages.length) { setPageIndex(pageIndex + 1); setLastSelectedIndex(null); return }
    if (!feed.hasNextPage) return
    const result = await feed.fetchNextPage()
    if (!result.isError && result.data && result.data.pages.length > pageIndex + 1) {
      setPageIndex(pageIndex + 1)
      setLastSelectedIndex(null)
    }
  }

  async function downloadSelection() {
    if (downloading || (!allSelected && selected.size < 2)) return
    setDownloading(true)
    setDownloadError('')
    try {
      const request = allSelected ? { all: true as const } : { assetIDs: [...selected] }
      const blob = audience === 'admin' ? await api.downloadAdminPhotos(sessionID, request) : await api.downloadParticipantPhotos(sessionID, request)
      saveArchive(blob, `${sessionName.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'session'}-photos.zip`)
    } catch (error) { setDownloadError(errorMessage(error)) }
    finally { setDownloading(false) }
  }

  return <div className="photo-gallery">
    <div className="photo-gallery-heading"><div><p className="eyebrow">{sessionName}</p><h1>Challenge photos</h1><p>{audience === 'admin' ? 'See every challenge photo, including hidden photos.' : 'Explore photos shared by people in this cafe.'}</p></div><button type="button" className="photo-gallery-secondary" onClick={() => void feed.refetch()} disabled={feed.isFetching}>Refresh</button></div>
    {sessionState === 'CLOSED' && <p className="photo-gallery-note">This session is closed. Its photos remain available to view and download.</p>}
    {moderationNotice && <p className="photo-gallery-note" role="status">{moderationNotice}</p>}
    {moderationError && <p className="photo-gallery-note" role="alert">Moderation failed: {moderationError}</p>}
    {feed.isPending ? <div className="photo-gallery-state" role="status">Loading photos…</div> : feed.isError && !feed.data ? <div className="photo-gallery-state" role="alert"><p>Couldn’t load photos: {errorMessage(feed.error)}</p><button type="button" className="photo-gallery-secondary" onClick={() => void feed.refetch()}>Try again</button></div> : <>
      {feed.isError && <p className="photo-gallery-note" role="alert">Couldn’t load more photos: {errorMessage(feed.error)} <button type="button" onClick={() => void feed.refetch()}>Try again</button></p>}
      {pages[0]?.items.length === 0 ? <div className="photo-gallery-state"><h2>No challenge photos yet</h2><p>Photos will appear here after a photo challenge is completed.</p></div> : <>
        <div className="photo-gallery-toolbar" aria-label="Photo selection"><p role="status">{selectionLabel}</p><div className="photo-gallery-actions"><button type="button" className="photo-gallery-secondary" onClick={() => { setAllSelected(false); setSelected((prior) => new Set([...prior, ...photos.map((photo) => photo.assetID)])); setLastSelectedIndex(null) }}>Select this page</button><button type="button" className="photo-gallery-secondary" onClick={() => { setAllSelected(true); setSelected(new Set()); setLastSelectedIndex(null) }}>Select all session photos</button><button type="button" className="photo-gallery-secondary" onClick={() => { setAllSelected(false); setSelected(new Set()); setLastSelectedIndex(null); setDownloadError('') }}>Clear selection</button>{!allSelected && selectedPhoto ? <a className="photo-gallery-primary" href={originalDownloadURL(selectedPhoto)}>Download original</a> : <button type="button" className="photo-gallery-primary" disabled={downloading || (!allSelected && selected.size === 0)} onClick={() => void downloadSelection()}>{downloading ? 'Preparing download…' : 'Download photos'}</button>}</div></div>
        {allSelected && <p className="photo-gallery-selection-note">The download includes every photo you can access in this session, including pages you haven’t opened. Clear selection to choose individual photos.</p>}
        {downloadError && <p className="photo-gallery-note" role="alert">Download failed: {downloadError}</p>}
        <div className="photo-gallery-grid">{photos.map((photo, index) => <article key={photo.assetID} className="photo-gallery-card"><div className="photo-gallery-image">{failedPreviews.has(photo.assetID) ? <div className="photo-gallery-missing">Preview unavailable <button type="button" onClick={() => setFailedPreviews((prior) => { const next = new Set(prior); next.delete(photo.assetID); return next })}>Retry preview</button></div> : <img src={photo.previewURL} alt={`${photo.challengeTitle} by ${photo.uploadedBy}`} loading="lazy" onError={() => setFailedPreviews((prior) => new Set(prior).add(photo.assetID))} />}</div><div className="photo-gallery-card-body"><div><strong>{photo.challengeTitle}</strong><small>By {photo.uploadedBy} · <time dateTime={photo.createdAt}>{new Date(photo.createdAt).toLocaleDateString(undefined, { dateStyle: 'medium' })}</time></small>{photo.hidden && <span className="photo-gallery-hidden">Hidden from guests</span>}</div><div className="photo-gallery-card-actions"><label><input type="checkbox" checked={allSelected || selected.has(photo.assetID)} disabled={allSelected} onClick={(event) => togglePhoto(photo, index, event.shiftKey)} onChange={() => {}} aria-label={`Select ${photo.challengeTitle} by ${photo.uploadedBy}`} /> Select</label><button type="button" onClick={() => setDetail(photo)}>View</button></div>{audience === 'admin' && <div className="photo-gallery-moderation"><button type="button" aria-label={`${photo.hidden ? 'Restore' : 'Hide'} ${photo.challengeTitle} by ${photo.uploadedBy}`} disabled={moderatingID !== null} onClick={() => void moderate(photo, photo.hidden ? 'restore' : 'hide')}>{photo.hidden ? 'Restore' : 'Hide'}</button><button type="button" aria-label={`Delete ${photo.challengeTitle} by ${photo.uploadedBy}`} disabled={moderatingID !== null} onClick={() => void moderate(photo, 'delete')}>Delete</button></div>}</div></article>)}</div>
        <div className="photo-gallery-pagination"><button type="button" className="photo-gallery-secondary" disabled={pageIndex === 0} onClick={() => { setPageIndex(pageIndex - 1); setLastSelectedIndex(null) }}>Previous page</button><span>Page {pageIndex + 1}</span><button type="button" className="photo-gallery-secondary" disabled={feed.isFetchingNextPage || (!feed.hasNextPage && pageIndex + 1 >= pages.length)} onClick={() => void nextPage()}>{feed.isFetchingNextPage ? 'Loading…' : 'Next page'}</button></div>
      </>}
    </>}
    {detail && <PhotoDetail photo={detail} onClose={() => setDetail(null)} onModerate={audience === 'admin' ? (photo, action) => { void moderate(photo, action) } : undefined} busy={moderatingID !== null} />}
  </div>
}

export function AdminPhotoGalleryPage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId/photos' })
  const session = useQuery({ queryKey: ['admin', 'session', sessionId], queryFn: () => api.getSession(sessionId), retry: false })
  return <AdminLayout><Link to="/admin/sessions/$sessionId" params={{ sessionId }} className="back-link">← Session details</Link>{session.isPending ? <div role="status">Loading session…</div> : session.isError ? <div role="alert">Couldn’t load session: {errorMessage(session.error)} <button type="button" onClick={() => void session.refetch()}>Try again</button></div> : <PhotoGallery key={sessionId} audience="admin" sessionID={sessionId} sessionName={session.data.name} sessionState={session.data.state} />}</AdminLayout>
}

export function GuestPhotoGalleryPage() {
  const [session] = useState(readGuestSession)
  const navigate = useNavigate()
  const context = useQuery({ queryKey: ['participant', 'context', session?.sessionID], queryFn: () => api.getParticipantContext(session!.sessionID), enabled: Boolean(session), retry: false })
  useEffect(() => { if (session && isUnauthorized(context.error)) void navigate({ to: '/s/$publicSlug', params: { publicSlug: session.publicSlug }, replace: true }) }, [context.error, navigate, session])
  return <GuestShell><Link to="/app/dashboard" className="back-link">← Your cafe</Link>{!session ? <div className="photo-gallery-state"><h1>Open your invitation link</h1><p>Join a cafe to see its photos.</p></div> : context.isPending ? <div role="status">Loading your cafe…</div> : context.isError ? <div role="alert">Couldn’t load your cafe: {errorMessage(context.error)} <button type="button" onClick={() => void context.refetch()}>Try again</button></div> : <PhotoGallery key={session.sessionID} audience="participant" sessionID={session.sessionID} sessionName={context.data.session.name} sessionState={context.data.session.state} />}</GuestShell>
}
