import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@heroui/react'
import { Link, useParams } from '@tanstack/react-router'
import { api, errorMessage, type ParticipantSummary } from './api'
import { AdminLayout, LoadError, Loading, Notice } from './AdminPages'

function displayDate(value: string) {
  return new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

function cleanName(value: string) {
  return value.trim().replace(/\s+/g, ' ')
}

function validName(value: string) {
  return value.length > 0 && Array.from(value).length <= 80 && !/[\p{Cc}\p{Cf}]/u.test(value)
}

function parseAmount(value: string): number | null {
  const trimmed = value.trim()
  if (!/^[+-]?\d+$/.test(trimmed)) return null
  const amount = Number(trimmed)
  return Number.isSafeInteger(amount) && amount !== 0 && amount >= -2147483648 && amount <= 2147483647 ? amount : null
}

export function AdminParticipantsPage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId/participants' })
  return <AdminParticipantsScreen key={sessionId} sessionId={sessionId} />
}

function AdminParticipantsScreen({ sessionId }: { sessionId: string }) {
  const queryClient = useQueryClient()
  const session = useQuery({ queryKey: ['admin', 'session', sessionId], queryFn: () => api.getSession(sessionId) })
  const participants = useQuery({
    queryKey: ['admin', 'participants', sessionId],
    queryFn: () => api.listAdminParticipants(sessionId),
  })
  const [newName, setNewName] = useState('')
  const [createValidation, setCreateValidation] = useState('')
  const [success, setSuccess] = useState('')

  async function refresh() {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['admin', 'participants', sessionId] }),
      queryClient.invalidateQueries({ queryKey: ['admin', 'session', sessionId] }),
      queryClient.invalidateQueries({ queryKey: ['admin', 'sessions'] }),
      queryClient.invalidateQueries({ queryKey: ['admin', 'challenge-responses', sessionId] }),
      queryClient.invalidateQueries({ queryKey: ['admin', 'ledger', sessionId] }),
    ])
  }

  const create = useMutation({
    mutationFn: (name: string) => api.createAdminParticipant(sessionId, name),
    onSuccess: async () => {
      await refresh()
      setNewName('')
      setCreateValidation('')
      setSuccess('Participant added.')
    },
  })

  function submitCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (create.isPending || session.data?.state !== 'OPEN') return
    const name = cleanName(newName)
    if (/[\p{Cc}\p{Cf}]/u.test(newName) || !validName(name)) {
      setCreateValidation('Enter a name with 1 to 80 characters and no control characters.')
      return
    }
    setCreateValidation('')
    setSuccess('')
    create.mutate(name)
  }

  const state = session.data?.state
  const canManage = state === 'OPEN' || state === 'CLOSED'
  const isRefreshing = session.isFetching || participants.isFetching

  return <AdminLayout>
    <Link to="/admin/sessions/$sessionId" params={{ sessionId }} className="back-link">← Session details</Link>
    <div className="page-heading"><div><p className="eyebrow">Session activity</p><h1>Participants</h1><p>Manage the people, balances, and activity in this cafe.</p></div><Button variant="secondary" onPress={() => void refresh()} isDisabled={isRefreshing}>{isRefreshing && !participants.isPending ? 'Refreshing…' : 'Refresh'}</Button></div>
    {session.isPending ? <Loading label="Loading session…" /> : session.isError ? <LoadError error={session.error} retry={() => void session.refetch()} /> : <>
      <p className="participant-session-state"><span className={`state-badge state-badge--${state!.toLowerCase()}`}>{state!.toLowerCase()}</span>{state === 'CLOSED' ? 'This session is closed. You can correct existing records and balances, but cannot add participants.' : state === 'OPEN' ? 'You can add participants and update their records while this session is open.' : 'Participant changes are unavailable in this session state.'}</p>
      {success && <p className="success-notice" role="status">{success}</p>}
      <div className="participants-layout">
        <section aria-labelledby="participant-list-title"><div className="section-heading"><h2 id="participant-list-title">All participants</h2>{participants.data && <span>{participants.data.length} total</span>}</div>
          {participants.isPending ? <Loading label="Loading participants…" /> : participants.isError ? <LoadError error={participants.error} retry={() => void participants.refetch()} /> : participants.data.length === 0 ? <div className="empty-panel"><h3>No participants yet</h3><p>Guests will appear here after they join this cafe.</p>{state === 'OPEN' && <a href="#add-participant">Add a participant →</a>}</div> : <div className="participant-admin-list" aria-label="Participants">{participants.data.map((participant) => <ParticipantCard key={participant.id} sessionId={sessionId} participant={participant} canManage={canManage} onChanged={refresh} />)}</div>}
        </section>
        {state === 'OPEN' && <section className="form-card participant-create" id="add-participant" aria-labelledby="add-participant-title"><p className="eyebrow">During the session</p><h2 id="add-participant-title">Add participant</h2><p className="subtle-copy">Create a place for someone before they join. They can claim it by entering this name at the guest link.</p><form className="admin-form" onSubmit={submitCreate} noValidate><label className="field"><span>Participant name <b>*</b></span><input value={newName} onChange={(event) => setNewName(event.target.value)} maxLength={160} autoComplete="off" /></label>{createValidation && <Notice>{createValidation}</Notice>}{create.isError && <Notice>{errorMessage(create.error)}</Notice>}<Button type="submit" variant="primary" isDisabled={create.isPending}>{create.isPending ? 'Adding…' : 'Add participant'}</Button></form></section>}
      </div>
    </>}
  </AdminLayout>
}

function ParticipantCard({ sessionId, participant, canManage, onChanged }: {
  sessionId: string
  participant: ParticipantSummary
  canManage: boolean
  onChanged: () => Promise<void>
}) {
  const [expanded, setExpanded] = useState(false)
  const [action, setAction] = useState<'rename' | 'adjust' | null>(null)
  const [name, setName] = useState(participant.displayName)
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [validation, setValidation] = useState('')
  const [success, setSuccess] = useState('')
  const [showLedger, setShowLedger] = useState(false)
  const [showResponses, setShowResponses] = useState(false)
  const queryClient = useQueryClient()
  const ledger = useQuery({
    queryKey: ['admin', 'ledger', sessionId, participant.id],
    queryFn: () => api.listAdminParticipantLedger(sessionId, participant.id),
    enabled: expanded && showLedger,
  })

  const rename = useMutation({
    mutationFn: (displayName: string) => api.renameAdminParticipant(sessionId, participant.id, displayName),
    onSuccess: async () => {
      await onChanged()
      setAction(null)
      setSuccess('Name updated.')
    },
  })
  const status = useMutation({
    mutationFn: (active: boolean) => api.setAdminParticipantActive(sessionId, participant.id, active),
    onSuccess: async (_, active) => {
      await onChanged()
      setSuccess(active ? 'Participant reactivated.' : 'Participant deactivated.')
    },
  })
  const adjust = useMutation({
    mutationFn: ({ value, reason }: { value: number; reason: string }) => api.createAdminLedgerAdjustment(sessionId, participant.id, value, reason),
    onSuccess: async () => {
      await onChanged()
      await queryClient.invalidateQueries({ queryKey: ['admin', 'ledger', sessionId, participant.id] })
      setAmount('')
      setNote('')
      setAction(null)
      setSuccess('Balance adjusted.')
    },
  })
  const busy = rename.isPending || status.isPending || adjust.isPending
  const parsedAmount = parseAmount(amount)
  const nextBalance = parsedAmount === null ? null : participant.balance + parsedAmount
  const canPreview = nextBalance !== null && Number.isSafeInteger(nextBalance)
  const validBalance = canPreview && nextBalance >= 0

  function open(next: 'rename' | 'adjust') {
    if (busy || !canManage) return
    setAction(next)
    setName(participant.displayName)
    setAmount('')
    setNote('')
    setValidation('')
    setSuccess('')
    rename.reset()
    status.reset()
    adjust.reset()
  }

  function submitRename(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !canManage) return
    const cleaned = cleanName(name)
    if (/[\p{Cc}\p{Cf}]/u.test(name) || !validName(cleaned)) {
      setValidation('Enter a name with 1 to 80 characters and no control characters.')
      return
    }
    setValidation('')
    rename.mutate(cleaned)
  }

  function changeStatus() {
    if (busy || !canManage) return
    if (participant.isActive && !window.confirm(`Deactivate ${participant.displayName}? They will lose access until reactivated.`)) return
    setSuccess('')
    status.reset()
    status.mutate(!participant.isActive)
  }

  function submitAdjustment(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !canManage) return
    if (parsedAmount === null) {
      setValidation('Enter a non-zero whole number between -2147483648 and 2147483647.')
      return
    }
    if (!note.trim() || /[\p{Cc}\p{Cf}]/u.test(note)) {
      setValidation('Enter a note without control characters.')
      return
    }
    if (!validBalance) {
      setValidation('This adjustment would make the balance negative or too large.')
      return
    }
    if (parsedAmount < 0 && !window.confirm(`Subtract ${Math.abs(parsedAmount)} from ${participant.displayName}? New balance: ${nextBalance}.`)) return
    setValidation('')
    adjust.mutate({ value: parsedAmount, reason: note.trim() })
  }

  return <article className="participant-admin-card" aria-labelledby={`participant-${participant.id}`}>
    <div className="participant-card-heading"><h3 id={`participant-${participant.id}`}>{participant.displayName}</h3><span className={`state-badge state-badge--${participant.isActive ? 'open' : 'closed'}`}>{participant.isActive ? 'Active' : 'Inactive'}</span><Button className="participant-expand" size="sm" variant="tertiary" aria-expanded={expanded} aria-controls={`participant-details-${participant.id}`} aria-label={`${expanded ? 'Hide' : 'Show'} details for ${participant.displayName}`} onPress={() => setExpanded(!expanded)}>{expanded ? 'Hide details' : 'Show details'} <span aria-hidden="true">{expanded ? '−' : '+'}</span></Button></div>
    <div id={`participant-details-${participant.id}`} className="participant-card-details" hidden={!expanded}>{expanded && <>
    <dl><div><dt>Balance</dt><dd>{participant.balance}</dd></div><div><dt>Orders</dt><dd>{participant.orderCount}</dd></div><div><dt>Challenges completed</dt><dd>{participant.challengeCompletionCount}</dd></div><div><dt>Joined</dt><dd>{displayDate(participant.joinedAt)}</dd></div><div><dt>Last seen</dt><dd>{displayDate(participant.lastSeenAt)}</dd></div></dl>
    {canManage && <div className="participant-card-actions"><Button size="sm" variant="secondary" onPress={() => open('rename')} isDisabled={busy}>Edit name</Button><Button size="sm" variant="secondary" onPress={() => open('adjust')} isDisabled={busy}>Adjust balance</Button><Button size="sm" variant="tertiary" onPress={changeStatus} isDisabled={busy}>{status.isPending ? 'Updating…' : participant.isActive ? 'Deactivate' : 'Reactivate'}</Button></div>}
    <div className="participant-card-actions"><Button size="sm" variant="tertiary" aria-expanded={showLedger} aria-controls={`participant-ledger-${participant.id}`} onPress={() => setShowLedger(!showLedger)}>{showLedger ? 'Hide ledger' : 'View ledger'}</Button><Button size="sm" variant="tertiary" aria-expanded={showResponses} aria-controls={`participant-responses-${participant.id}`} onPress={() => setShowResponses(!showResponses)}>{showResponses ? 'Hide challenge responses' : 'View challenge responses'}</Button></div>
    {showLedger && <section id={`participant-ledger-${participant.id}`} className="participant-ledger" aria-label={`Ledger for ${participant.displayName}`}>
      <h4>Ledger history</h4>
      {ledger.isPending ? <p>Loading ledger…</p> : ledger.isError ? <LoadError error={ledger.error} retry={() => void ledger.refetch()} /> : ledger.data.length === 0 ? <p>No ledger entries yet.</p> : <ol>{ledger.data.map((entry) => <li key={entry.id}><span>{entry.reason.replaceAll('_', ' ').toLowerCase()}</span><strong>{entry.amount > 0 ? '+' : ''}{entry.amount}</strong><time dateTime={entry.createdAt}>{displayDate(entry.createdAt)}</time>{entry.note && <p>{entry.note}</p>}</li>)}</ol>}
    </section>}
    {showResponses && <ParticipantResponses sessionId={sessionId} participant={participant} />}
    {canManage && action === 'rename' && <form className="participant-action-form" onSubmit={submitRename} noValidate><h4>Edit name</h4><label className="field"><span>Name for {participant.displayName}</span><input value={name} onChange={(event) => setName(event.target.value)} maxLength={160} /></label>{validation && <Notice>{validation}</Notice>}{rename.isError && <Notice>{errorMessage(rename.error)}</Notice>}<div className="participant-card-actions"><Button size="sm" variant="primary" type="submit" isDisabled={busy}>{rename.isPending ? 'Saving…' : 'Save name'}</Button><Button size="sm" variant="tertiary" onPress={() => setAction(null)} isDisabled={busy}>Cancel</Button></div></form>}
    {canManage && action === 'adjust' && <form className="participant-action-form" onSubmit={submitAdjustment} noValidate><h4>Adjust balance</h4><div className="participant-adjust-fields"><label className="field"><span>Amount for {participant.displayName}</span><input inputMode="numeric" value={amount} onChange={(event) => setAmount(event.target.value)} placeholder="+5 or -5" /></label><label className="field"><span>Reason note <b>*</b></span><textarea rows={2} value={note} onChange={(event) => setNote(event.target.value)} /></label></div><p className="participant-balance-preview" aria-live="polite">Current balance: <strong>{participant.balance}</strong>{canPreview && <> → Resulting balance: <strong>{nextBalance}</strong></>}</p>{validation && <Notice>{validation}</Notice>}{adjust.isError && <Notice>{errorMessage(adjust.error)}</Notice>}<div className="participant-card-actions"><Button size="sm" variant="primary" type="submit" isDisabled={busy}>{adjust.isPending ? 'Applying…' : 'Apply adjustment'}</Button><Button size="sm" variant="tertiary" onPress={() => setAction(null)} isDisabled={busy}>Cancel</Button></div></form>}
    {status.isError && <Notice>{errorMessage(status.error)}</Notice>}
    {success && <p className="success-notice" role="status">{success}</p>}
    </>}</div>
  </article>
}

function ParticipantResponses({ sessionId, participant }: { sessionId: string; participant: ParticipantSummary }) {
  const responses = useQuery({
    queryKey: ['admin', 'challenge-responses', sessionId, participant.id],
    queryFn: () => api.listAdminParticipantChallengeResponses(sessionId, participant.id),
  })

  return <section id={`participant-responses-${participant.id}`} className="participant-responses" aria-label={`Challenge responses for ${participant.displayName}`}>
    <h4>Challenge responses</h4>
    {responses.isPending ? <p role="status">Loading challenge responses…</p> : responses.isError ? <LoadError error={responses.error} retry={() => void responses.refetch()} /> : responses.data.length === 0 ? <p>No challenges completed yet.</p> : <ul className="participant-response-list">{responses.data.map((challenge) => <li key={challenge.challengeID}>
      <h5>{challenge.challengeTitle}</h5>
      <p className="participant-completion-count">Completed {challenge.completionCount} {challenge.completionCount === 1 ? 'time' : 'times'}</p>
      {challenge.responses && challenge.responses.length > 0 && <ol>{challenge.responses.map((entry) => <li key={entry.id}>
        <time dateTime={entry.completedAt}>{displayDate(entry.completedAt)}</time>
        {entry.response.text && <p className="participant-response-text">{entry.response.text}</p>}
        {entry.photoAssetID && <ResponsePhoto sessionId={sessionId} assetId={entry.photoAssetID} challengeTitle={challenge.challengeTitle} />}
        {entry.photoHidden && !entry.photoUnavailable && <p className="subtle-copy">Photo hidden from guests.</p>}
        {entry.photoUnavailable && <p className="subtle-copy">Photo unavailable.</p>}
        {!entry.response.text && !entry.photoAssetID && !entry.photoUnavailable && <p className="subtle-copy">No response recorded.</p>}
      </li>)}</ol>}
    </li>)}</ul>}
  </section>
}

function ResponsePhoto({ sessionId, assetId, challengeTitle }: { sessionId: string; assetId: string; challengeTitle: string }) {
  const [failed, setFailed] = useState(false)
  const base = `/api/admin/sessions/${encodeURIComponent(sessionId)}/assets/${encodeURIComponent(assetId)}`
  return failed ? <p className="subtle-copy">Photo unavailable.</p> : <a className="participant-response-photo" href={`${base}/content`} target="_blank" rel="noreferrer"><img src={`${base}/preview`} alt={`Photo response for ${challengeTitle}`} loading="lazy" onError={() => setFailed(true)} /><span>View full photo ↗</span></a>
}
