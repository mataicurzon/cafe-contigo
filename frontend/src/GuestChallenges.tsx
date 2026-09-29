import { useEffect, useState, type FormEvent } from 'react'
import { Button } from '@heroui/react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { api, ApiError, errorMessage, isUnauthorized, type ParticipantChallenge, type ParticipantContext } from './api'
import { Notice } from './AdminPages'
import { GuestShell } from './GuestDashboard'
import { readGuestSession } from './guestSession'

export function GuestChallengesPage() {
  return <GuestChallengesScreen />
}

export function GuestChallengeDetailPage() {
  const { challengeId } = useParams({ from: '/app/challenges/$challengeId' })
  return <GuestChallengesScreen challengeID={challengeId} />
}

function GuestChallengesScreen({ challengeID }: { challengeID?: string }) {
  const [session] = useState(readGuestSession)
  const [responseText, setResponseText] = useState('')
  const [validation, setValidation] = useState('')
  const [success, setSuccess] = useState('')
  const [showHistory, setShowHistory] = useState(false)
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
  const complete = useMutation({
    mutationFn: (response: { text?: string }) => api.completeChallenge(session!.sessionID, challengeID!, response),
    onSuccess: (result) => {
      queryClient.setQueryData<ParticipantChallenge[]>(challengeKey, (list) => list?.map((item) => item.id === challengeID ? { ...item, completed: true } : item))
      queryClient.setQueryData<ParticipantContext>(contextKey, (current) => current && { ...current, balance: result.balance })
      void queryClient.invalidateQueries({ queryKey: challengeKey })
      void queryClient.invalidateQueries({ queryKey: contextKey })
      void queryClient.invalidateQueries({ queryKey: historyKey })
      setSuccess(`Challenge complete. You earned ${result.ledgerEntry?.amount ?? 0} points. Your balance is ${result.balance}.`)
      setValidation('')
      setResponseText('')
    },
    onError: (error) => {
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
    const text = responseText.trim()
    if (challenge.evidenceType === 'TEXT' && !text) {
      setValidation('Add a response before completing this challenge.')
      return
    }
    setValidation('')
    setSuccess('')
    complete.mutate(challenge.evidenceType === 'TEXT' ? { text } : {})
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
      {success && <p className="success-notice" role="status">{success}</p>}
      {complete.isError && <Notice>{isUnauthorized(complete.error) ? 'Returning to your cafe link…' : errorMessage(complete.error)}</Notice>}
      {open && !(challenge.completed && challenge.repeatPolicy === 'ONCE_PER_PARTICIPANT') && <form className="admin-form" onSubmit={(event) => submit(event, challenge)} noValidate>
        {challenge.evidenceType === 'TEXT' && <label className="field"><span>Your response</span><textarea rows={4} value={responseText} onChange={(event) => { setResponseText(event.target.value); setValidation(''); complete.reset() }} /></label>}
        {validation && <Notice>{validation}</Notice>}
        <Button type="submit" variant="primary" isDisabled={complete.isPending}>{complete.isPending ? 'Completing…' : 'Complete challenge'}</Button>
      </form>}
    </section>}
  </GuestShell>

  return <GuestShell>
    <div className="participant-kicker"><span className="eyebrow">Your cafe</span><span className={`state-badge state-badge--${context.data.session.state.toLowerCase()}`}>{context.data.session.state.toLowerCase()}</span></div>
    <div className="guest-challenges-heading"><div><h1>Challenges</h1><p>Take part and earn points together.</p></div><Link to="/app/dashboard" className="back-link">Your balance: {context.data.balance}</Link></div>
    {!open && <p className="guest-challenge-note">This cafe is closed. You can view challenges, but can’t complete them now.</p>}
    {challenges.data.length === 0 ? <section className="participant-state"><h2>No challenges yet</h2><p>Your host hasn’t added any active challenges for this cafe.</p></section> : <div className="guest-challenge-list">{challenges.data.map((item) => <Link key={item.id} to="/app/challenges/$challengeId" params={{ challengeId: item.id }} className="guest-challenge-card">
      <span><strong>{item.title}</strong><small>{item.description || (item.evidenceType === 'TEXT' ? 'Share a response to complete.' : 'Ready when you are.')}</small></span>
      <span className="guest-challenge-reward">{item.rewardAmount} points</span>
      {item.completed && <span className="guest-challenge-done">Completed{item.repeatPolicy === 'REPEATABLE' ? ' before' : ''}</span>}
      <span aria-hidden="true">→</span>
    </Link>)}</div>}
    <section className="participant-state" aria-label="Completion history">
      <Button variant="secondary" onPress={() => setShowHistory((shown) => !shown)}>{showHistory ? 'Hide past completions' : 'View past completions'}</Button>
      {showHistory && (history.isPending ? <p role="status">Loading past completions…</p> : history.isError ? <p role="alert">{errorMessage(history.error)} <Button variant="secondary" onPress={() => void history.refetch()}>Try again</Button></p> : history.data.length === 0 ? <p>No past completions yet.</p> : <div className="guest-challenge-list">{history.data.map((entry) => <article className="guest-challenge-card" key={entry.id}><span><strong>{entry.challengeTitle}</strong><small>{new Date(entry.completedAt).toLocaleDateString()}</small></span><span className="guest-challenge-reward">{entry.earnedAmount} points earned</span></article>)}</div>)}
    </section>
  </GuestShell>
}
