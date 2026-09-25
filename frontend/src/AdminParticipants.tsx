import { useQuery } from '@tanstack/react-query'
import { Button } from '@heroui/react'
import { Link, useParams } from '@tanstack/react-router'
import { api } from './api'
import { AdminLayout, LoadError, Loading } from './AdminPages'

function displayDate(value: string) {
  return new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

export function AdminParticipantsPage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId/participants' })
  const participants = useQuery({
    queryKey: ['admin', 'participants', sessionId],
    queryFn: () => api.listAdminParticipants(sessionId),
  })

  return <AdminLayout>
    <Link to="/admin/sessions/$sessionId" params={{ sessionId }} className="back-link">← Session details</Link>
    <div className="page-heading"><div><p className="eyebrow">Session activity</p><h1>Participants</h1><p>Balances and completed challenges for this cafe.</p></div><Button variant="secondary" onPress={() => void participants.refetch()} isDisabled={participants.isFetching}>{participants.isFetching ? 'Refreshing…' : 'Refresh'}</Button></div>
    {participants.isPending ? <Loading label="Loading participants…" /> : participants.isError ? <LoadError error={participants.error} retry={() => void participants.refetch()} /> : participants.data.length === 0 ? <div className="empty-panel"><h2>No participants yet</h2><p>Guests will appear here after they join this cafe.</p></div> : <section className="participant-admin-list" aria-label="Participants">{participants.data.map((participant) => <article className="participant-admin-card" key={participant.id}>
      <h2>{participant.displayName}</h2>
      <dl><div><dt>Balance</dt><dd>{participant.balance}</dd></div><div><dt>Challenges completed</dt><dd>{participant.challengeCompletionCount}</dd></div><div><dt>Joined</dt><dd>{displayDate(participant.joinedAt)}</dd></div><div><dt>Last seen</dt><dd>{displayDate(participant.lastSeenAt)}</dd></div></dl>
    </article>)}</section>}
  </AdminLayout>
}
