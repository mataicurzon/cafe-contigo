import { useEffect, useState } from 'react'
import { Button } from '@heroui/react'
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { api, errorMessage, isUnauthorized } from './api'
import { AdminLayout, LoadError, Loading } from './AdminPages'
import { AdminPhotoCarousel } from './AdminPhotoCarousel'
import { SessionMetricsGrid } from './SessionMetricsGrid'
import './AdminMetrics.css'

export function AdminMetricsPage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId/metrics' })
  return <AdminMetricsScreen key={sessionId} sessionId={sessionId} />
}

function AdminMetricsScreen({ sessionId }: { sessionId: string }) {
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const session = useQuery({
    queryKey: ['admin', 'session', sessionId], queryFn: () => api.getSession(sessionId), retry: false,
  })
  const metrics = useQuery({
    queryKey: ['admin', 'metrics', sessionId], queryFn: () => api.getAdminMetrics(sessionId), retry: false,
    refetchInterval: visible ? 5000 : false,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: false,
  })
  const { refetch } = metrics

  useEffect(() => {
    const refreshWhenVisible = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      if (nowVisible) void refetch()
    }
    document.addEventListener('visibilitychange', refreshWhenVisible)
    return () => document.removeEventListener('visibilitychange', refreshWhenVisible)
  }, [refetch])

  if (session.isPending) return <AdminLayout className="admin-metrics-page"><Loading label="Loading session…" /></AdminLayout>
  if (session.isError) return <AdminLayout className="admin-metrics-page"><LoadError error={session.error} retry={() => void session.refetch()} /></AdminLayout>

  return <AdminLayout className="admin-metrics-page">
    <Link to="/admin/sessions/$sessionId" params={{ sessionId }} className="back-link">← Session details</Link>
    <div className="page-heading admin-metrics-heading"><div><p className="eyebrow">Live dashboard</p><div className="admin-metrics-title"><h1>{session.data.name}</h1><span className={`state-badge state-badge--${session.data.state.toLowerCase()}`}>{session.data.state.toLowerCase()}</span></div><p>Eight live measures of this cafe. Updates every five seconds while this tab is visible.</p></div><Button variant="secondary" onPress={() => void refetch()} isDisabled={metrics.isFetching}>{metrics.isFetching ? 'Refreshing…' : 'Refresh now'}</Button></div>
    {metrics.isPending ? <Loading label="Loading live metrics…" /> : metrics.isError && !metrics.data ? <LoadError error={metrics.error} retry={() => void refetch()} /> : <>
      {isUnauthorized(metrics.error) ? <Loading label="Returning to sign in…" /> : <>
        {metrics.isError && <p className="admin-metrics-refresh-error" role="alert">Couldn’t refresh the metrics: {errorMessage(metrics.error)} <Button variant="secondary" size="sm" onPress={() => void refetch()}>Try again</Button></p>}
        <SessionMetricsGrid metrics={metrics.data!} />
        <AdminPhotoCarousel sessionID={sessionId} sessionState={session.data.state} />
      </>}
    </>}
  </AdminLayout>
}
