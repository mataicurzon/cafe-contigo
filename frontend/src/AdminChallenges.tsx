import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@heroui/react'
import { Link, useParams } from '@tanstack/react-router'
import { api, errorMessage, type Challenge, type ChallengeFields } from './api'
import { AdminLayout, LoadError, Loading, Notice } from './AdminPages'

type FormFields = Omit<ChallengeFields, 'rewardAmount' | 'sortOrder'> & { rewardAmount: string; sortOrder: string }
type StatusFilter = 'all' | 'active' | 'inactive'

const emptyFields: FormFields = {
  title: '', description: '', rewardAmount: '1', evidenceType: 'NONE',
  repeatPolicy: 'ONCE_PER_PARTICIPANT', sortOrder: '0', isActive: true,
}

function fieldsFromChallenge(challenge: Challenge): FormFields {
  return {
    title: challenge.title, description: challenge.description,
    rewardAmount: String(challenge.rewardAmount), evidenceType: challenge.evidenceType,
    repeatPolicy: challenge.repeatPolicy, sortOrder: String(challenge.sortOrder), isActive: challenge.isActive,
  }
}

function formatEvidence(value: Challenge['evidenceType']) {
  switch (value) {
    case 'TEXT': return 'Text response'
    case 'PHOTO': return 'Photo'
    case 'TEXT_AND_PHOTO': return 'Text and photo'
    default: return 'No response'
  }
}

export function AdminChallengesPage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId/challenges' })
  return <AdminChallengesScreen key={sessionId} sessionId={sessionId} />
}

function AdminChallengesScreen({ sessionId }: { sessionId: string }) {
  const queryClient = useQueryClient()
  const queryKey = ['admin', 'challenges', sessionId]
  const challenges = useQuery({ queryKey, queryFn: () => api.listAdminChallenges(sessionId) })
  const [editingID, setEditingID] = useState<string | null>(null)
  const [fields, setFields] = useState<FormFields>(emptyFields)
  const [validation, setValidation] = useState('')
  const [success, setSuccess] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const visibleChallenges = challenges.data?.filter((challenge) => statusFilter === 'all' || challenge.isActive === (statusFilter === 'active')) ?? []

  function resetForm() {
    setEditingID(null)
    setFields(emptyFields)
    setValidation('')
  }

  const save = useMutation({
    mutationFn: (input: ChallengeFields) => editingID
      ? api.updateAdminChallenge(sessionId, editingID, input)
      : api.createAdminChallenge(sessionId, input),
    onSuccess: async () => {
      const message = editingID ? 'Challenge saved.' : 'Challenge created.'
      await queryClient.invalidateQueries({ queryKey })
      remove.reset()
      resetForm()
      setSuccess(message)
    },
  })
  const deactivate = useMutation({
    mutationFn: (challenge: Challenge) => api.updateAdminChallenge(sessionId, challenge.id, { isActive: false }),
    onSuccess: async (_, challenge) => {
      await queryClient.invalidateQueries({ queryKey })
      remove.reset()
      if (editingID === challenge.id) resetForm()
      setSuccess('Challenge deactivated.')
    },
  })
  const remove = useMutation({
    mutationFn: (challenge: Challenge) => api.deleteAdminChallenge(sessionId, challenge.id),
    onSuccess: async (result, challenge) => {
      await queryClient.invalidateQueries({ queryKey })
      if (editingID === challenge.id) resetForm()
      setSuccess(result ? 'Challenge removed from setup; history retained.' : 'Challenge deleted.')
    },
  })
  const busy = save.isPending || deactivate.isPending || remove.isPending

  function confirmDelete(challenge: Challenge) {
    if (!window.confirm(`Delete ${challenge.title}? Challenges with completion history will be kept as inactive for history and removed from setup.`)) return
    setSuccess('')
    remove.reset()
    remove.mutate(challenge)
  }

  function edit(challenge: Challenge) {
    setEditingID(challenge.id)
    setFields(fieldsFromChallenge(challenge))
    setValidation('')
    setSuccess('')
    save.reset()
    remove.reset()
    document.getElementById('challenge-title')?.focus()
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const title = fields.title.trim()
    const reward = Number(fields.rewardAmount)
    const order = Number(fields.sortOrder)
    if (!title) { setValidation('Add a challenge title.'); return }
    if (!/^\d+$/.test(fields.rewardAmount) || !Number.isSafeInteger(reward) || reward > 2147483647) {
      setValidation('Enter a non-negative whole number of points.'); return
    }
    if (!/^-?\d+$/.test(fields.sortOrder) || !Number.isSafeInteger(order) || order < -2147483648 || order > 2147483647) {
      setValidation('Enter a whole number for sort order.'); return
    }
    setValidation('')
    setSuccess('')
    save.mutate({ ...fields, title, rewardAmount: reward, sortOrder: order })
  }

  return <AdminLayout>
    <Link to="/admin/sessions/$sessionId" params={{ sessionId }} className="back-link">← Session details</Link>
    <div className="page-heading"><div><p className="eyebrow">Session setup</p><h1>Challenges</h1><p>Set up ways for guests to earn points.</p></div><a className="heading-anchor" href="#challenge-form">+ New challenge</a></div>
    {success && <p className="success-notice" role="status">{success}</p>}
    <div className="sessions-layout"><section aria-labelledby="challenge-list-title"><div className="section-heading"><h2 id="challenge-list-title">{statusFilter === 'all' ? 'All challenges' : statusFilter === 'active' ? 'Active challenges' : 'Inactive challenges'}</h2>{challenges.data && <span>{statusFilter === 'all' ? `${challenges.data.length} total` : `${visibleChallenges.length} of ${challenges.data.length} shown`}</span>}</div>
      <label className="field challenge-status-filter"><span>Challenge status</span><select value={statusFilter} onChange={(event) => setStatusFilter(event.target.value as StatusFilter)}><option value="all">All</option><option value="active">Active</option><option value="inactive">Inactive</option></select></label>
      {challenges.isPending ? <Loading label="Loading challenges…" /> : challenges.isError ? <LoadError error={challenges.error} retry={() => void challenges.refetch()} /> : challenges.data.length === 0 ? <div className="empty-panel"><h3>No challenges yet.</h3><p>Create one to give guests a way to earn points.</p><a href="#challenge-form">Create a challenge →</a></div> : visibleChallenges.length === 0 ? <div className="empty-panel"><h3>No {statusFilter} challenges.</h3><p>Choose another status to see other challenges.</p></div> : <div className="challenge-list">{visibleChallenges.map((challenge) => <article className="challenge-card" key={challenge.id}>
        <div className="session-list-title"><h3>{challenge.title}</h3><span className={`state-badge state-badge--${challenge.isActive ? 'open' : 'closed'}`}>{challenge.isActive ? 'Active' : 'Inactive'}</span></div>
        {challenge.description && <p>{challenge.description}</p>}
        <div className="challenge-meta"><span>{challenge.rewardAmount} points</span><span>{formatEvidence(challenge.evidenceType)}</span><span>{challenge.repeatPolicy === 'REPEATABLE' ? 'Repeatable' : 'Once per guest'}</span><span>Order {challenge.sortOrder}</span></div>
        <div className="challenge-actions"><Button size="sm" variant="secondary" onPress={() => edit(challenge)} isDisabled={busy}>Edit</Button>{challenge.isActive && <Button size="sm" variant="tertiary" onPress={() => deactivate.mutate(challenge)} isDisabled={busy}>Deactivate</Button>}<Button size="sm" variant="tertiary" onPress={() => confirmDelete(challenge)} isDisabled={busy}>Delete</Button></div>
      </article>)}</div>}
      {deactivate.isError && <Notice>{errorMessage(deactivate.error)}</Notice>}
      {remove.isError && <Notice>{errorMessage(remove.error)}</Notice>}
    </section>
    <section className="form-card" id="challenge-form" aria-labelledby="challenge-form-title"><p className="eyebrow">{editingID ? 'Update a challenge' : 'Add a challenge'}</p><h2 id="challenge-form-title">{editingID ? 'Edit challenge' : 'New challenge'}</h2><p className="subtle-copy">Guests can complete active challenges while the session is open. Deleting a completed challenge removes it from setup and keeps its history available.</p>
      <form className="admin-form" onSubmit={submit} noValidate>
        <label className="field"><span>Title <b>*</b></span><input id="challenge-title" value={fields.title} onChange={(e) => setFields({ ...fields, title: e.target.value })} /></label>
        <label className="field"><span>Description</span><textarea rows={3} value={fields.description} onChange={(e) => setFields({ ...fields, description: e.target.value })} /></label>
        <label className="field"><span>Reward points <b>*</b></span><input type="number" min="0" step="1" value={fields.rewardAmount} onChange={(e) => setFields({ ...fields, rewardAmount: e.target.value })} /></label>
        <label className="field"><span>Response required</span><select value={fields.evidenceType} onChange={(e) => setFields({ ...fields, evidenceType: e.target.value as ChallengeFields['evidenceType'] })}><option value="NONE">No response</option><option value="TEXT">Text response</option><option value="PHOTO">Photo</option><option value="TEXT_AND_PHOTO">Text and photo</option></select></label>
        <label className="field"><span>Repeat policy</span><select value={fields.repeatPolicy} onChange={(e) => setFields({ ...fields, repeatPolicy: e.target.value as ChallengeFields['repeatPolicy'] })}><option value="ONCE_PER_PARTICIPANT">Once per guest</option><option value="REPEATABLE">Repeatable</option></select></label>
        <label className="field"><span>Sort order</span><input type="number" step="1" value={fields.sortOrder} onChange={(e) => setFields({ ...fields, sortOrder: e.target.value })} /><small>Lower numbers appear first.</small></label>
        <label className="challenge-active"><input type="checkbox" checked={fields.isActive} onChange={(e) => setFields({ ...fields, isActive: e.target.checked })} /> Active</label>
        {validation && <Notice>{validation}</Notice>}{save.isError && <Notice>{errorMessage(save.error)}</Notice>}
        <div className="challenge-form-actions"><Button type="submit" variant="primary" isDisabled={busy}>{save.isPending ? 'Saving…' : editingID ? 'Save challenge' : 'Create challenge'}</Button>{editingID && <Button variant="secondary" onPress={() => { resetForm(); save.reset() }} isDisabled={busy}>Cancel</Button>}</div>
      </form>
    </section></div>
  </AdminLayout>
}
