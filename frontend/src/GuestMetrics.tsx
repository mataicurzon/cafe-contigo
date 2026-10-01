import { useEffect, useState } from 'react'
import { Button } from '@heroui/react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { api, errorMessage, isUnauthorized } from './api'
import { GuestShell } from './GuestDashboard'
import { guestSessionChangedEvent, readGuestSession } from './guestSession'
import { SessionMetricsGrid } from './SessionMetricsGrid'
import './GuestMetrics.css'

export function GuestMetricsPage() {
  const [session, setSession] = useState(readGuestSession)
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const navigate = useNavigate()
  const metrics = useQuery({
    queryKey: ['participant', 'metrics', session?.sessionID],
    queryFn: () => api.getParticipantMetrics(session!.sessionID),
    enabled: Boolean(session), retry: false,
    refetchInterval: visible ? 5000 : false,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: false,
  })
  const { refetch } = metrics

  useEffect(() => {
    const updateSession = () => setSession(readGuestSession())
    window.addEventListener(guestSessionChangedEvent, updateSession)
    window.addEventListener('storage', updateSession)
    return () => {
      window.removeEventListener(guestSessionChangedEvent, updateSession)
      window.removeEventListener('storage', updateSession)
    }
  }, [])

  useEffect(() => {
    const refreshWhenVisible = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      if (nowVisible && session) void refetch()
    }
    document.addEventListener('visibilitychange', refreshWhenVisible)
    return () => document.removeEventListener('visibilitychange', refreshWhenVisible)
  }, [refetch, session])

  useEffect(() => {
    if (session && isUnauthorized(metrics.error)) {
      void navigate({ to: '/s/$publicSlug', params: { publicSlug: session.publicSlug }, replace: true })
    }
  }, [metrics.error, navigate, session])

  if (!session) return <GuestShell><section className="participant-state"><p className="eyebrow">Cafe metrics</p><h1>Open your invitation link</h1><p>We couldn’t find a saved cafe on this browser. Open the link from your host to join.</p><Link to="/" className="participant-action">Go to Cafe Contigo</Link></section></GuestShell>
  if (metrics.isPending) return <GuestShell><section className="participant-state" role="status"><p className="eyebrow">Cafe metrics</p><h1>Gathering the numbers…</h1></section></GuestShell>
  if (isUnauthorized(metrics.error)) return <GuestShell><section className="participant-state" role="status"><h1>Returning to your cafe link…</h1></section></GuestShell>
  if (metrics.isError && !metrics.data) return <GuestShell><section className="participant-state"><p className="eyebrow">Cafe metrics</p><h1>We couldn’t load the metrics</h1><p>{errorMessage(metrics.error)}</p><Button onPress={() => void refetch()}>Try again</Button></section></GuestShell>

  return <GuestShell>
    <div className="guest-metrics-heading"><p className="eyebrow">Your cafe</p><h1>Live metrics</h1><p>A look at the people, challenges, and drinks bringing this cafe together.</p></div>
    {metrics.isError && <p className="guest-metrics-refresh-error" role="alert">Couldn’t refresh the metrics: {errorMessage(metrics.error)} <Button variant="secondary" onPress={() => void refetch()}>Try again</Button></p>}
    <SessionMetricsGrid metrics={metrics.data!} />
  </GuestShell>
}
