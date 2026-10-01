import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@heroui/react'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { api, errorMessage, isUnauthorized, type Session, type SessionFields, type SessionState } from './api'
import { rememberGuestSession } from './guestSession'
import { writeCart } from './guestCart'
import './AdminPages.css'

const emptyFields: SessionFields = { name: '', description: '', publicSlug: '', startsAt: null, endsAt: null }

function slugify(value: string) {
  return value.toLowerCase().normalize('NFKD').replace(/[\u0300-\u036f]/g, '').replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
}

function localDateTime(value: string | null) {
  if (!value) return ''
  const date = new Date(value)
  const pad = (part: number) => String(part).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function toISO(value: string) {
  return value ? new Date(value).toISOString() : null
}

function displayDate(value: string | null) {
  return value ? new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : 'Not scheduled'
}

function StateBadge({ state }: { state: SessionState }) {
  return <span className={`state-badge state-badge--${state.toLowerCase()}`}>{state.toLowerCase()}</span>
}

export function Notice({ children }: { children: ReactNode }) {
  return <p className="form-notice" role="alert">{children}</p>
}

function Brand({ to = '/' }: { to?: '/' | '/admin/sessions' }) {
  return <Link to={to} className="admin-brand"><span className="admin-brand-mark" aria-hidden="true">☕</span><span>Cafe Contigo</span></Link>
}

export function AdminLayout({ children, className = '', focused = false }: { children: ReactNode; className?: string; focused?: boolean }) {
  const navigate = useNavigate()
  const { sessionId } = useParams({ strict: false })
  const queryClient = useQueryClient()
  const [logoutError, setLogoutError] = useState('')
  const logout = useMutation({ mutationFn: api.logout, onSuccess: () => {
    queryClient.clear()
    void navigate({ to: '/admin/login' })
  }, onError: (error) => setLogoutError(errorMessage(error)) })

  useEffect(() => {
    const redirect = () => {
      queryClient.clear()
      void navigate({ to: '/admin/login' })
    }
    window.addEventListener('admin-auth-expired', redirect)
    return () => window.removeEventListener('admin-auth-expired', redirect)
  }, [navigate, queryClient])

  return <div className={`admin-page ${className}`}>
    <header className="admin-header"><div className="admin-header-inner"><Brand to="/admin/sessions" /><div className="admin-header-actions"><span className="admin-header-label">Host workspace</span><Button variant="tertiary" size="sm" onPress={() => logout.mutate()} isDisabled={logout.isPending}>Log out</Button></div></div></header>
    {!focused && <div className="admin-navigation"><nav className="admin-workspace-nav" aria-label="Host navigation"><Link to="/admin/sessions" activeOptions={{ exact: true }}>All sessions</Link></nav>{sessionId && <nav className="admin-management-nav" aria-label="Session management"><Link to="/admin/sessions/$sessionId" params={{ sessionId }} activeOptions={{ exact: true }}>Session</Link><Link to="/admin/sessions/$sessionId/metrics" params={{ sessionId }}>Live metrics →</Link><Link to="/admin/sessions/$sessionId/queue" params={{ sessionId }}>Order queue →</Link><Link to="/admin/sessions/$sessionId/challenges" params={{ sessionId }}>Manage challenges →</Link><Link to="/admin/sessions/$sessionId/menu" params={{ sessionId }}>Manage menu →</Link><Link to="/admin/sessions/$sessionId/participants" params={{ sessionId }}>View participants →</Link><Link to="/admin/sessions/$sessionId/photos" params={{ sessionId }}>Photo gallery →</Link></nav>}</div>}
    {logoutError && <div className="admin-container"><Notice>{logoutError}</Notice></div>}
    <main className="admin-container">{children}</main>
    {!focused && <footer className="admin-footer">Cafe Contigo · Make room for good company.</footer>}
  </div>
}

export function Loading({ label }: { label: string }) {
  return <div className="loading-panel" role="status"><span className="loading-dot" aria-hidden="true" />{label}</div>
}

export function LoadError({ error, retry }: { error: unknown; retry: () => void }) {
  if (isUnauthorized(error)) return <Loading label="Returning to sign in…" />
  return <div className="empty-panel"><h2>We couldn't load this page.</h2><p>{errorMessage(error)}</p><Button variant="secondary" onPress={retry}>Try again</Button></div>
}

export function LoginPage() {
  const navigate = useNavigate()
  const [tenantSlug, setTenantSlug] = useState('')
  const [passcode, setPasscode] = useState('')
  const [validation, setValidation] = useState('')
  const login = useMutation({ mutationFn: () => api.login(tenantSlug.trim(), passcode), onSuccess: () => void navigate({ to: '/admin/sessions' }) })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!tenantSlug.trim() || !passcode) {
      setValidation('Enter your cafe slug and shared passcode.')
      return
    }
    setValidation('')
    login.mutate()
  }

  return <main className="login-page">
    <div className="login-heading"><Brand /><p className="eyebrow">Your host workspace</p><h1>Welcome back to the cafe.</h1><p>Sign in to set up your next gathering.</p></div>
    <section className="login-card" aria-labelledby="login-title">
      <div className="card-icon" aria-hidden="true">✦</div>
      <h2 id="login-title">Host sign in</h2>
      <p className="subtle-copy">Use the cafe slug and shared passcode from your setup.</p>
      <form onSubmit={submit} className="admin-form">
        <label className="field"><span>Cafe slug</span><input autoComplete="username" value={tenantSlug} onChange={(e) => setTenantSlug(e.target.value)} placeholder="e.g. home" autoCapitalize="none" spellCheck={false} /></label>
        <label className="field"><span>Shared passcode</span><input type="password" autoComplete="current-password" value={passcode} onChange={(e) => setPasscode(e.target.value)} placeholder="Enter passcode" /></label>
        {validation && <Notice>{validation}</Notice>}
        {login.isError && <Notice>{isUnauthorized(login.error) ? 'That cafe slug or passcode doesn’t match. Please try again.' : errorMessage(login.error)}</Notice>}
        <Button type="submit" variant="primary" size="lg" fullWidth isDisabled={login.isPending}>{login.isPending ? 'Signing in…' : 'Sign in'}</Button>
      </form>
    </section>
    <p className="login-footer">Good coffee starts with a little planning.</p>
  </main>
}

function SessionCard({ session }: { session: Session }) {
  return <article className="session-list-card">
    <div className="session-list-main"><div className="session-list-title"><h3>{session.name}</h3><StateBadge state={session.state} /></div><p>{session.description || 'A new cafe gathering in the making.'}</p><div className="session-meta"><span>/{session.publicSlug}</span><span>{session.startsAt ? displayDate(session.startsAt) : 'No date set'}</span></div></div>
    <Link to="/admin/sessions/$sessionId" params={{ sessionId: session.id }} className="session-card-link" aria-label={`Manage ${session.name}`}>Manage <span aria-hidden="true">→</span></Link>
  </article>
}

export function SessionsPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const sessions = useQuery({ queryKey: ['admin', 'sessions'], queryFn: api.listSessions })
  const [fields, setFields] = useState<SessionFields>(emptyFields)
  const [slugEdited, setSlugEdited] = useState(false)
  const [validation, setValidation] = useState('')
  const create = useMutation({ mutationFn: api.createSession, onSuccess: (session) => {
    queryClient.setQueryData<Session[]>(['admin', 'sessions'], (list) => [session, ...(list ?? [])])
    void navigate({ to: '/admin/sessions/$sessionId', params: { sessionId: session.id } })
  } })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!fields.name.trim() || !fields.publicSlug.trim()) {
      setValidation('Add a session name and public slug.')
      return
    }
    if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(fields.publicSlug)) {
      setValidation('Use lowercase letters, numbers, and single hyphens in the public slug.')
      return
    }
    if (fields.startsAt && fields.endsAt && new Date(fields.endsAt) < new Date(fields.startsAt)) {
      setValidation('The end time must be after the start time.')
      return
    }
    setValidation('')
    create.mutate({ ...fields, name: fields.name.trim() })
  }

  return <AdminLayout>
    <div className="page-heading"><div><p className="eyebrow">Host workspace</p><h1>Your cafe sessions</h1><p>Plan the gathering, then open the doors when you're ready.</p></div><a className="heading-anchor" href="#new-session">+ New session</a></div>
    <div className="sessions-layout"><section className="sessions-list" aria-labelledby="sessions-title"><div className="section-heading"><h2 id="sessions-title">All sessions</h2>{sessions.data && <span>{sessions.data.length} total</span>}</div>
      {sessions.isPending ? <Loading label="Loading sessions…" /> : sessions.isError ? <LoadError error={sessions.error} retry={() => void sessions.refetch()} /> : sessions.data.length === 0 ? <div className="empty-panel"><span className="empty-icon" aria-hidden="true">☕</span><h3>Your first cafe starts here.</h3><p>Create a session to prepare the details and invite guests.</p><a href="#new-session">Create a session →</a></div> : <div className="session-list">{sessions.data.map((session) => <SessionCard key={session.id} session={session} />)}</div>}
    </section>
    <section className="form-card" id="new-session" aria-labelledby="create-title"><p className="eyebrow">Make a new gathering</p><h2 id="create-title">New session</h2><p className="subtle-copy">You can refine these details later. Every new session starts as a draft.</p><form className="admin-form" onSubmit={submit}>
      <label className="field"><span>Session name <b>*</b></span><input value={fields.name} onChange={(e) => { const name = e.target.value; setFields((current) => ({ ...current, name, publicSlug: slugEdited ? current.publicSlug : slugify(name) })) }} placeholder="Sunday Cafe" /></label>
      <label className="field"><span>Public link slug <b>*</b></span><div className="slug-input"><span>/s/</span><input value={fields.publicSlug} onChange={(e) => { setSlugEdited(true); setFields((current) => ({ ...current, publicSlug: e.target.value })) }} placeholder="sunday-cafe" autoCapitalize="none" spellCheck={false} /></div><small>Guests will use this link when the session opens.</small></label>
      <label className="field"><span>Description</span><textarea rows={3} value={fields.description} onChange={(e) => setFields((current) => ({ ...current, description: e.target.value }))} placeholder="Coffee, conversation, and something sweet." /></label>
      <div className="form-row"><DateField label="Start time" value={fields.startsAt} onChange={(startsAt) => setFields((current) => ({ ...current, startsAt }))} /><DateField label="End time" value={fields.endsAt} onChange={(endsAt) => setFields((current) => ({ ...current, endsAt }))} /></div>
      {validation && <Notice>{validation}</Notice>}{create.isError && <Notice>{errorMessage(create.error)}</Notice>}
      <Button type="submit" variant="primary" size="lg" fullWidth isDisabled={create.isPending}>{create.isPending ? 'Creating…' : 'Create draft session'}</Button>
    </form></section></div>
  </AdminLayout>
}

function DateField({ label, value, onChange }: { label: string; value: string | null; onChange: (value: string | null) => void }) {
  return <label className="field"><span>{label}</span><input type="datetime-local" value={localDateTime(value)} onChange={(e) => onChange(toISO(e.target.value))} /></label>
}

export function SessionDetailPage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId' })
  return <SessionDetailScreen key={sessionId} sessionId={sessionId} />
}

function SessionDetailScreen({ sessionId }: { sessionId: string }) {
  const queryClient = useQueryClient()
  const session = useQuery({ queryKey: ['admin', 'session', sessionId], queryFn: () => api.getSession(sessionId) })
  const [fields, setFields] = useState<SessionFields | null>(null)
  const [validation, setValidation] = useState('')
  const [copyMessage, setCopyMessage] = useState('')

  const displayedFields = fields ?? (session.data ? {
    name: session.data.name, description: session.data.description, publicSlug: session.data.publicSlug,
    startsAt: session.data.startsAt, endsAt: session.data.endsAt,
  } : emptyFields)

  function updateCached(updated: Session) {
    queryClient.setQueryData(['admin', 'session', sessionId], updated)
    void queryClient.invalidateQueries({ queryKey: ['admin', 'sessions'] })
  }
  const save = useMutation({ mutationFn: () => api.updateSession(sessionId, displayedFields), onSuccess: (updated) => {
    updateCached(updated)
    setFields({ name: updated.name, description: updated.description, publicSlug: updated.publicSlug, startsAt: updated.startsAt, endsAt: updated.endsAt })
  } })
  const transition = useMutation({ mutationFn: (action: 'open' | 'close') => action === 'open' ? api.openSession(sessionId) : api.closeSession(sessionId), onSuccess: updateCached })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!displayedFields.name.trim() || !/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(displayedFields.publicSlug)) {
      setValidation('Enter a name and a valid lowercase public slug.')
      return
    }
    if (displayedFields.startsAt && displayedFields.endsAt && new Date(displayedFields.endsAt) < new Date(displayedFields.startsAt)) {
      setValidation('The end time must be after the start time.')
      return
    }
    setValidation('')
    save.mutate()
  }

  async function copyLink(url: string) {
    try { await navigator.clipboard.writeText(url); setCopyMessage('Link copied to clipboard.') }
    catch { setCopyMessage('Could not copy automatically. Select the link and copy it.') }
  }

  if (session.isPending) return <AdminLayout><Loading label="Loading session…" /></AdminLayout>
  if (session.isError) return <AdminLayout><LoadError error={session.error} retry={() => void session.refetch()} /></AdminLayout>

  const current = session.data
  const joinUrl = new URL(`/s/${current.publicSlug}`, window.location.origin).href
  const action = current.state === 'OPEN' ? 'close' : current.state === 'DRAFT' || current.state === 'CLOSED' ? 'open' : null

  return <AdminLayout>
    <Link to="/admin/sessions" className="back-link">← All sessions</Link>
    <div className="page-heading detail-heading"><div><div className="title-with-state"><h1>{current.name}</h1><StateBadge state={current.state} /></div><p>{current.description || 'Add a few words about this gathering.'}</p></div>{action && <Button variant={action === 'open' ? 'primary' : 'secondary'} size="lg" onPress={() => transition.mutate(action)} isDisabled={transition.isPending}>{transition.isPending ? 'Updating…' : action === 'open' ? current.state === 'CLOSED' ? 'Reopen session' : 'Open session' : 'Close session'}</Button>}</div>
    {transition.isError && <Notice>{errorMessage(transition.error)}</Notice>}
    <div className="detail-layout"><section className="form-card" aria-labelledby="details-title"><p className="eyebrow">Session setup</p><h2 id="details-title">Details</h2><p className="subtle-copy">Changes to the public slug will also change the guest link.</p><form className="admin-form" onSubmit={submit}>
      <label className="field"><span>Session name</span><input value={displayedFields.name} onChange={(e) => setFields({ ...displayedFields, name: e.target.value })} /></label>
      <label className="field"><span>Public link slug</span><div className="slug-input"><span>/s/</span><input value={displayedFields.publicSlug} onChange={(e) => setFields({ ...displayedFields, publicSlug: e.target.value })} autoCapitalize="none" spellCheck={false} /></div></label>
      <label className="field"><span>Description</span><textarea rows={4} value={displayedFields.description} onChange={(e) => setFields({ ...displayedFields, description: e.target.value })} /></label>
      <div className="form-row"><DateField label="Start time" value={displayedFields.startsAt} onChange={(startsAt) => setFields({ ...displayedFields, startsAt })} /><DateField label="End time" value={displayedFields.endsAt} onChange={(endsAt) => setFields({ ...displayedFields, endsAt })} /></div>
      {validation && <Notice>{validation}</Notice>}{save.isError && <Notice>{errorMessage(save.error)}</Notice>}
      {save.isSuccess && <p className="success-notice" role="status">Details saved.</p>}
      <Button type="submit" variant="primary" size="lg" isDisabled={save.isPending}>{save.isPending ? 'Saving…' : 'Save changes'}</Button>
    </form></section>
    <aside className="detail-side"><section className="share-card" aria-labelledby="share-title"><span className="share-card-icon" aria-hidden="true">↗</span><p className="eyebrow">For your guests</p><h2 id="share-title">The cafe link</h2><p>Share this URL or use it as your QR code payload. Guests can see the cafe when you open the session.</p><label className="field"><span>Guest URL / QR text</span><input readOnly value={joinUrl} onFocus={(event) => event.target.select()} /></label><Button variant="secondary" fullWidth onPress={() => void copyLink(joinUrl)}>Copy guest link</Button>{copyMessage && <p className="copy-status" role="status">{copyMessage}</p>}<a href={joinUrl} target="_blank" rel="noreferrer">Preview public link ↗</a></section>
      <section className="timeline-card"><h2>At a glance</h2><dl><div><dt>Planned start</dt><dd>{displayDate(current.startsAt)}</dd></div><div><dt>Planned end</dt><dd>{displayDate(current.endsAt)}</dd></div><div><dt>Opened</dt><dd>{displayDate(current.openedAt)}</dd></div><div><dt>Closed</dt><dd>{displayDate(current.closedAt)}</dd></div></dl></section>
    </aside></div>
  </AdminLayout>
}

export function PublicSessionPage() {
  const { publicSlug } = useParams({ from: '/s/$publicSlug' })
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [displayName, setDisplayName] = useState('')
  const [validation, setValidation] = useState('')
  const session = useQuery({ queryKey: ['public', 'session', publicSlug], queryFn: () => api.getPublicSession(publicSlug) })
  const shouldCheckParticipant = session.data?.state === 'OPEN' || session.data?.state === 'CLOSED'
  const participant = useQuery({
    queryKey: ['participant', 'context', session.data?.id],
    queryFn: () => api.getParticipantContext(session.data!.id),
    enabled: shouldCheckParticipant,
    retry: false,
  })
  const [joinAsSomeoneElse, setJoinAsSomeoneElse] = useState(false)
  const resume = () => {
    if (session.data && participant.isSuccess && !participant.isFetching) {
      rememberGuestSession({ sessionID: session.data.id, publicSlug })
      void navigate({ to: '/app/dashboard' })
    }
  }
  const join = useMutation({
    mutationFn: (name: string) => api.joinParticipant(publicSlug, name),
    onSuccess: (result) => {
      queryClient.removeQueries({ queryKey: ['participant'] })
      writeCart(result.session.id, { lines: [], note: '' })
      rememberGuestSession({ sessionID: result.session.id, publicSlug })
      void navigate({ to: '/app/dashboard' })
    },
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const name = displayName.trim().replace(/\s+/g, ' ')
    if (!name || Array.from(name).length > 80 || /[\p{Cc}\p{Cf}]/u.test(name)) {
      setValidation('Enter a display name with 1 to 80 characters.')
      return
    }
    setValidation('')
    join.mutate(name)
  }
  return <main className="guest-page"><Brand /><section className="guest-card">
    {session.isPending ? <Loading label="Finding your cafe…" /> : session.isError ? <><p className="eyebrow">Cafe Contigo</p><h1>{isUnauthorized(session.error) ? 'This cafe is unavailable.' : 'We couldn’t load this cafe.'}</h1><p>{session.error instanceof Error && 'status' in session.error && session.error.status === 404 ? 'Check the link with your host and try again.' : errorMessage(session.error)}</p><Button variant="secondary" onPress={() => void session.refetch()}>Try again</Button></> : <><p className="eyebrow">You're invited</p><h1>{session.data.name}</h1>{session.data.description && <p>{session.data.description}</p>}<StateBadge state={session.data.state} />
      {shouldCheckParticipant && participant.isPending ? <p className="guest-message" role="status">Checking your place in this cafe…</p> : shouldCheckParticipant && participant.isError && !isUnauthorized(participant.error) ? <div className="guest-message"><p>We couldn’t check your place. {errorMessage(participant.error)}</p><Button variant="secondary" onPress={() => void participant.refetch()}>Try again</Button></div> : shouldCheckParticipant && participant.isSuccess && !joinAsSomeoneElse ? <div className="guest-message">
        <p>Welcome back, <strong>{participant.data.participant.displayName}</strong>. Would you like to resume?</p>
        <Button onPress={resume} isDisabled={participant.isFetching}>Continue as {participant.data.participant.displayName}</Button>
        {session.data.state === 'OPEN' && <Button variant="secondary" onPress={() => setJoinAsSomeoneElse(true)}>Join as someone else</Button>}
      </div> : session.data.state === 'OPEN' ? <form className="admin-form guest-join-form" onSubmit={submit} noValidate>
        <p className="guest-form-heading">Come on in</p>
        <label className="field"><span>Your name</span><input value={displayName} onChange={(event) => { setDisplayName(event.target.value); setValidation(''); join.reset() }} placeholder="How should we call you?" autoComplete="name" maxLength={160} /></label>
        <p className="guest-form-hint">Choose a name others will recognize. If it’s taken, add your last name or an initial.</p>
        {(validation || join.isError) && <Notice>{validation || errorMessage(join.error)}</Notice>}
        <Button type="submit" isDisabled={join.isPending}>{join.isPending ? 'Joining…' : 'Join this cafe'}</Button>
      </form> : <p className="guest-message">{session.data.state === 'DRAFT' ? 'Your host is still getting the cafe ready.' : 'This cafe has finished for now.'}</p>}
    </>}
  </section></main>
}
