import { useEffect, useRef, useState, type ChangeEvent, type CSSProperties, type FormEvent } from 'react'
import { Button, Modal } from '@heroui/react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useParams } from '@tanstack/react-router'
import { api, ApiError, errorMessage, isUnauthorized, type ParticipantChallenge, type ParticipantContext } from './api'
import { Notice } from './AdminPages'
import { GuestShell } from './GuestDashboard'
import { readGuestSession } from './guestSession'

type Submission =
  | { kind: 'json'; response: { text?: string } }
  | { kind: 'photo'; response: { text?: string }; file: File; key: string }

type PhotoAttempt = { key: string; file: File; text: string; uncertain: boolean }

type ChallengeCompletion = { title: string; points: number; balance: number }

declare module '@tanstack/react-router' {
  interface HistoryState {
    challengeCompletion?: ChallengeCompletion
  }
}

const photoMIMETypes = ['image/jpeg', 'image/png', 'image/webp']
const photoAccept = `${photoMIMETypes.join(',')},.jpg,.jpeg,.png,.webp`

function photoEvidence(type: ParticipantChallenge['evidenceType']) {
  return type === 'PHOTO' || type === 'TEXT_AND_PHOTO'
}

function supportedPhoto(file: File) {
  if (/\.(heic|heif)$/i.test(file.name)) return false
  return !file.type || file.type === 'application/octet-stream' || photoMIMETypes.includes(file.type)
}

function newSubmissionKey() {
  const random = new Uint8Array(16)
  crypto.getRandomValues(random)
  return `photo-${Array.from(random, (byte) => byte.toString(16).padStart(2, '0')).join('')}`
}

function formatPhotoSize(bytes: number) {
  return bytes < 1_000_000 ? `${Math.ceil(bytes / 1_000)} KB` : `${(bytes / 1_000_000).toFixed(1)} MB`
}

export function GuestChallengesPage() {
  const completion = useLocation({ select: (location) => location.state.challengeCompletion })
  const [celebration, setCelebration] = useState(completion)
  const navigate = useNavigate()

  // Consume the receipt so refresh and back navigation do not replay the celebration.
  useEffect(() => {
    if (completion) void navigate({
      to: '/app/challenges', replace: true,
      state: (state) => ({ ...state, challengeCompletion: undefined }),
    })
  }, [completion, navigate])

  return <>
    <GuestChallengesScreen />
    <Modal.Backdrop isOpen={Boolean(celebration)} onOpenChange={(open) => { if (!open) setCelebration(undefined) }} className="challenge-success-backdrop">
      <Modal.Container placement="center" size="sm">
        <Modal.Dialog className="challenge-success-dialog" aria-describedby="challenge-success-description">
          <Modal.CloseTrigger aria-label="Close celebration" onPress={() => setCelebration(undefined)} />
          <div className="challenge-success-art" aria-hidden="true">
            <span className="challenge-success-check">✓</span>
            {Array.from({ length: 12 }, (_, index) => <span key={index} className="challenge-success-sparkle" style={{
              '--sparkle-angle': `${index * 30}deg`,
              '--sparkle-delay': `${(index % 4) * 90}ms`,
              '--sparkle-distance': `${index % 2 ? 88 : 112}px`,
            } as CSSProperties}>✦</span>)}
          </div>
          <Modal.Header><Modal.Heading>Challenge complete!</Modal.Heading></Modal.Header>
          <Modal.Body>
            <p className="challenge-success-title">{celebration?.title}</p>
            <p className="challenge-success-points">+{celebration?.points ?? 0}<span>points earned</span></p>
            <p id="challenge-success-description">You earned {celebration?.points ?? 0} points. Your balance is {celebration?.balance ?? 0}.</p>
          </Modal.Body>
          <Modal.Footer><Button autoFocus variant="primary" onPress={() => setCelebration(undefined)}>Keep exploring</Button></Modal.Footer>
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  </>
}

export function GuestChallengeDetailPage() {
  const { challengeId } = useParams({ from: '/app/challenges/$challengeId' })
  return <GuestChallengesScreen key={challengeId} challengeID={challengeId} />
}

function GuestChallengesScreen({ challengeID }: { challengeID?: string }) {
  const [session] = useState(readGuestSession)
  const [responseText, setResponseText] = useState('')
  const [selectedPhoto, setSelectedPhoto] = useState<File | null>(null)
  const [photoPreview, setPhotoPreview] = useState<string | null>(null)
  const [photoAttempt, setPhotoAttempt] = useState<PhotoAttempt | null>(null)
  const [unavailablePreviews, setUnavailablePreviews] = useState<string[]>([])
  const [checkingHistory, setCheckingHistory] = useState(false)
  const [validation, setValidation] = useState('')
  const [showHistory, setShowHistory] = useState(false)
  const cameraInput = useRef<HTMLInputElement>(null)
  const libraryInput = useRef<HTMLInputElement>(null)
  const previewURL = useRef<string | null>(null)
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const contextKey = ['participant', 'context', session?.sessionID]
  const challengeKey = ['participant', 'challenges', session?.sessionID]
  const historyKey = ['participant', 'completionHistory', session?.sessionID]
  const context = useQuery({
    queryKey: contextKey, queryFn: () => api.getParticipantContext(session!.sessionID),
    enabled: Boolean(session), retry: false,
  })
  const challenges = useQuery({
    queryKey: challengeKey, queryFn: () => api.listParticipantChallenges(session!.sessionID),
    enabled: Boolean(session) && context.isSuccess, retry: false,
  })
  const history = useQuery({
    queryKey: historyKey, queryFn: () => api.listParticipantCompletionHistory(session!.sessionID),
    enabled: Boolean(session) && context.isSuccess && showHistory, retry: false,
  })
  useEffect(() => () => {
    if (previewURL.current) URL.revokeObjectURL(previewURL.current)
  }, [])

  function selectPhoto(file: File | null) {
    if (previewURL.current) URL.revokeObjectURL(previewURL.current)
    const url = file && typeof URL.createObjectURL === 'function' ? URL.createObjectURL(file) : null
    previewURL.current = url
    setPhotoPreview(url)
    setSelectedPhoto(file)
  }

  function clearPhotoInputs() {
    if (cameraInput.current) cameraInput.current.value = ''
    if (libraryInput.current) libraryInput.current.value = ''
  }

  function choosePhoto(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    if (!file) return
    selectPhoto(file)
    setPhotoAttempt(null)
    setValidation('')
    complete.reset()
  }

  function changeText(value: string) {
    setResponseText(value)
    setPhotoAttempt(null)
    setValidation('')
    complete.reset()
  }

  const complete = useMutation({
    mutationFn: (submission: Submission) => submission.kind === 'photo'
      ? api.completePhotoChallenge(session!.sessionID, challengeID!, submission.response, submission.file, submission.key)
      : api.completeChallenge(session!.sessionID, challengeID!, submission.response),
    onSuccess: (result, submission) => {
      queryClient.setQueryData<ParticipantChallenge[]>(challengeKey, (list) => list?.map((item) => item.id === challengeID ? { ...item, completed: true } : item))
      queryClient.setQueryData<ParticipantContext>(contextKey, (current) => current && { ...current, balance: result.balance })
      void queryClient.invalidateQueries({ queryKey: challengeKey })
      void queryClient.invalidateQueries({ queryKey: contextKey })
      void queryClient.invalidateQueries({ queryKey: historyKey })
      setValidation('')
      setResponseText('')
      if (submission.kind === 'photo') {
        selectPhoto(null)
        setPhotoAttempt(null)
        clearPhotoInputs()
      }
      void navigate({ to: '/app/challenges', state: { challengeCompletion: {
        title: challenges.data?.find((item) => item.id === challengeID)?.title ?? 'Cafe challenge',
        points: result.ledgerEntry?.amount ?? 0, balance: result.balance,
      } } })
    },
    onError: (error, submission) => {
      if (submission.kind === 'photo' && (!(error instanceof ApiError) || error.status >= 500)) {
        setPhotoAttempt((attempt) => attempt?.key === submission.key ? { ...attempt, uncertain: true } : attempt)
      }
      if (error instanceof ApiError && error.status === 409 && error.code === 'CONFLICT') {
        void queryClient.invalidateQueries({ queryKey: contextKey })
        void queryClient.invalidateQueries({ queryKey: challengeKey })
      } else if (error instanceof ApiError && error.status === 422) {
        void queryClient.invalidateQueries({ queryKey: challengeKey })
      }
    },
  })

  useEffect(() => {
    if (session && [context.error, challenges.error, history.error, complete.error].some((error) => isUnauthorized(error))) {
      void navigate({ to: '/s/$publicSlug', params: { publicSlug: session.publicSlug }, replace: true })
    }
  }, [challenges.error, complete.error, context.error, history.error, navigate, session])

  function submit(event: FormEvent<HTMLFormElement>, challenge: ParticipantChallenge) {
    event.preventDefault()
    if (complete.isPending) return
    const text = photoAttempt?.uncertain ? photoAttempt.text : responseText.trim()
    if ((challenge.evidenceType === 'TEXT' || challenge.evidenceType === 'TEXT_AND_PHOTO') && !text) {
      setValidation('Add a response before completing this challenge.')
      return
    }
    if (photoEvidence(challenge.evidenceType)) {
      const file = photoAttempt?.uncertain ? photoAttempt.file : selectedPhoto
      if (!file) { setValidation('Take a photo or choose one from your library.'); return }
      if (file.size === 0) { setValidation('This photo is empty. Choose another photo.'); return }
      if (!supportedPhoto(file)) { setValidation('Choose a JPEG, PNG, or WebP photo. HEIC and HEIF are not supported.'); return }
      const maxBytes = context.data?.maxUploadBytes || 40_000_000
      if (file.size > maxBytes) { setValidation(`This photo is too large. Choose one under ${formatPhotoSize(maxBytes)}.`); return }
      const key = photoAttempt?.key ?? newSubmissionKey()
      if (!photoAttempt) setPhotoAttempt({ key, file, text, uncertain: false })
      setValidation('')
      complete.mutate({ kind: 'photo', response: challenge.evidenceType === 'TEXT_AND_PHOTO' ? { text } : {}, file, key })
      return
    }
    setValidation('')
    complete.mutate({ kind: 'json', response: challenge.evidenceType === 'TEXT' ? { text } : {} })
  }

  async function startDifferentSubmission() {
    if (!session || !challengeID || !photoAttempt) return
    setCheckingHistory(true)
    try {
      const entries = await api.listParticipantCompletionHistory(session.sessionID)
      queryClient.setQueryData(historyKey, entries)
      const found = entries.some((entry) => entry.challengeID === challengeID)
      const warning = found
        ? 'A completion for this challenge appears in your history. Another photo may award points again. Start a different submission?'
        : 'The previous upload may still have succeeded. Another photo may award points again. Start a different submission?'
      if (window.confirm(warning)) {
        setPhotoAttempt(null)
        setValidation('')
        complete.reset()
      }
    } catch {
      setValidation('Could not check your completion history. Retry the same photo before starting another submission.')
    } finally {
      setCheckingHistory(false)
    }
  }

  if (!session) return <GuestShell><section className="participant-state"><p className="eyebrow">Challenges</p><h1>Open your invitation link</h1><p>We couldn’t find a saved cafe on this browser. Open the link from your host to join.</p><Link to="/" className="participant-action">Go to Cafe Contigo</Link></section></GuestShell>
  if (context.isPending) return <GuestShell><section className="participant-state" role="status"><h1>Loading your cafe…</h1></section></GuestShell>
  if (context.isError) return <GuestShell><section className="participant-state"><h1>We couldn’t load your cafe</h1><p>{isUnauthorized(context.error) ? 'Returning to your cafe link…' : errorMessage(context.error)}</p>{!isUnauthorized(context.error) && <Button variant="secondary" onPress={() => void context.refetch()}>Try again</Button>}</section></GuestShell>
  if (challenges.isPending) return <GuestShell><section className="participant-state" role="status"><h1>Loading challenges…</h1></section></GuestShell>
  if (challenges.isError) return <GuestShell><section className="participant-state"><h1>We couldn’t load challenges</h1><p>{isUnauthorized(challenges.error) ? 'Returning to your cafe link…' : errorMessage(challenges.error)}</p>{!isUnauthorized(challenges.error) && <Button variant="secondary" onPress={() => void challenges.refetch()}>Try again</Button>}</section></GuestShell>

  const open = context.data.session.state === 'OPEN'
  const challenge = challengeID ? challenges.data.find((item) => item.id === challengeID) : null

  if (challengeID) return <GuestShell>
    <Link to="/app/challenges" className="back-link">← All challenges</Link>
    {!challenge ? <section className="participant-state"><h1>Challenge unavailable</h1><p>This challenge may have been removed or deactivated. See the current challenges for this cafe.</p><Link to="/app/challenges" className="participant-action">All challenges</Link></section> : <section className="guest-challenge-detail">
      <p className="eyebrow">Cafe challenge</p><h1>{challenge.title}</h1>
      {challenge.description && <p>{challenge.description}</p>}
      <div className="challenge-meta"><span>{challenge.rewardAmount} points</span><span>{challenge.repeatPolicy === 'REPEATABLE' ? 'Repeatable' : 'Once per guest'}</span>{challenge.completed && <span>Completed</span>}</div>
      {!open && <p className="guest-challenge-note">This cafe is closed. Challenges are read-only.</p>}
      {open && challenge.completed && challenge.repeatPolicy === 'ONCE_PER_PARTICIPANT' && <p className="guest-challenge-note">You’ve completed this challenge. Thanks for taking part!</p>}
      {complete.isError && <Notice>{isUnauthorized(complete.error) ? 'Returning to your cafe link…' : photoAttempt?.uncertain ? 'The upload may have completed. Retry this same photo to check safely without earning points twice.' : errorMessage(complete.error)}</Notice>}
      {open && !(challenge.completed && challenge.repeatPolicy === 'ONCE_PER_PARTICIPANT') && <form className="admin-form" onSubmit={(event) => submit(event, challenge)} noValidate>
        {(challenge.evidenceType === 'TEXT' || challenge.evidenceType === 'TEXT_AND_PHOTO') && <label className="field"><span>Your response</span><textarea rows={4} value={responseText} onChange={(event) => changeText(event.target.value)} disabled={complete.isPending || Boolean(photoAttempt?.uncertain)} /></label>}
        {photoEvidence(challenge.evidenceType) && <div className="guest-photo-upload">
          <p className="guest-photo-upload-title">Add one photo</p>
          <p className="guest-photo-help">JPEG, PNG, or WebP, up to {formatPhotoSize(context.data.maxUploadBytes || 40_000_000)}. If your phone saves HEIC photos, use its JPEG setting or take a new photo here.</p>
          <div className="guest-photo-choices">
            <input ref={cameraInput} className="guest-photo-input" type="file" accept={photoAccept} capture="environment" aria-label="Take photo input" aria-hidden="true" tabIndex={-1} onChange={choosePhoto} disabled={complete.isPending || Boolean(photoAttempt?.uncertain)} />
            <input ref={libraryInput} className="guest-photo-input" type="file" accept={photoAccept} aria-label="Choose from library input" aria-hidden="true" tabIndex={-1} onChange={choosePhoto} disabled={complete.isPending || Boolean(photoAttempt?.uncertain)} />
            <button className="guest-photo-choice" type="button" onClick={() => cameraInput.current?.click()} disabled={complete.isPending || Boolean(photoAttempt?.uncertain)}>Take photo</button>
            <button className="guest-photo-choice" type="button" onClick={() => libraryInput.current?.click()} disabled={complete.isPending || Boolean(photoAttempt?.uncertain)}>Choose from library</button>
          </div>
          {selectedPhoto && <div className="guest-photo-selected">
            {photoPreview && <img src={photoPreview} alt="Selected photo preview" />}
            <div><strong>{selectedPhoto.name || 'Selected photo'}</strong><span>{formatPhotoSize(selectedPhoto.size)}</span></div>
            <button type="button" onClick={() => { selectPhoto(null); setPhotoAttempt(null); clearPhotoInputs(); setValidation(''); complete.reset() }} disabled={complete.isPending || Boolean(photoAttempt?.uncertain)}>Remove</button>
          </div>}
          <p className="guest-photo-sharing">Other participants in this session can view and download this photo.</p>
        </div>}
        {validation && <Notice>{validation}</Notice>}
        <Button type="submit" variant="primary" isDisabled={complete.isPending || checkingHistory} className="guest-challenge-submit">{complete.isPending ? photoEvidence(challenge.evidenceType) ? 'Uploading photo…' : 'Completing…' : photoAttempt?.uncertain ? 'Retry same photo' : photoEvidence(challenge.evidenceType) ? 'Upload photo and complete' : 'Complete challenge'}</Button>
        {photoAttempt?.uncertain && <button className="guest-photo-different" type="button" onClick={() => void startDifferentSubmission()} disabled={checkingHistory}>{checkingHistory ? 'Checking history…' : 'Start a different submission'}</button>}
      </form>}
    </section>}
  </GuestShell>

  return <GuestShell>
    <div className="participant-kicker"><span className="eyebrow">Your cafe</span><span className={`state-badge state-badge--${context.data.session.state.toLowerCase()}`}>{context.data.session.state.toLowerCase()}</span></div>
    <div className="guest-challenges-heading"><div><h1>Challenges</h1><p>Take part and earn points together.</p></div><Link to="/app/dashboard" className="back-link">Your balance: {context.data.balance}</Link></div>
    {!open && <p className="guest-challenge-note">This cafe is closed. You can view challenges, but can’t complete them now.</p>}
    {challenges.data.length === 0 ? <section className="participant-state"><h2>No challenges yet</h2><p>Your host hasn’t added any active challenges for this cafe.</p></section> : <div className="guest-challenge-list">{challenges.data.map((item) => <Link key={item.id} to="/app/challenges/$challengeId" params={{ challengeId: item.id }} className="guest-challenge-card">
      <span><strong>{item.title}</strong><small>{item.description || (photoEvidence(item.evidenceType) ? 'Add a photo to complete.' : item.evidenceType === 'TEXT' ? 'Share a response to complete.' : 'Ready when you are.')}</small></span>
      <span className="guest-challenge-reward">{item.rewardAmount} points</span>
      {item.completed && <span className="guest-challenge-done">Completed{item.repeatPolicy === 'REPEATABLE' ? ' before' : ''}</span>}
      <span aria-hidden="true">→</span>
    </Link>)}</div>}
    <section className="participant-state" aria-label="Completion history">
      <Button variant="secondary" onPress={() => setShowHistory((shown) => !shown)}>{showHistory ? 'Hide past completions' : 'View past completions'}</Button>
      {showHistory && (history.isPending ? <p role="status">Loading past completions…</p> : history.isError ? <p role="alert">{errorMessage(history.error)} <Button variant="secondary" onPress={() => void history.refetch()}>Try again</Button></p> : history.data.length === 0 ? <p>No past completions yet.</p> : <div className="guest-challenge-list">{history.data.map((entry) => <article className="guest-challenge-card guest-history-card" key={entry.id}>
        {entry.photoAssetID && (unavailablePreviews.includes(entry.id) ? <span className="guest-history-photo-fallback">Photo unavailable</span> : <a href={`/api/sessions/${encodeURIComponent(session.sessionID)}/assets/${encodeURIComponent(entry.photoAssetID)}/content`} className="guest-history-photo-link" aria-label={`View photo for ${entry.challengeTitle}`}><img src={`/api/sessions/${encodeURIComponent(session.sessionID)}/assets/${encodeURIComponent(entry.photoAssetID)}/preview`} alt={`Photo for ${entry.challengeTitle}`} loading="lazy" onError={() => setUnavailablePreviews((current) => [...current, entry.id])} /></a>)}
        <span><strong>{entry.challengeTitle}</strong><small>{new Date(entry.completedAt).toLocaleDateString()}</small></span><span className="guest-challenge-reward">{entry.earnedAmount} points earned</span>
      </article>)}</div>)}
    </section>
  </GuestShell>
}
