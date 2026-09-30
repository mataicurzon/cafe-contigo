import { useEffect, useState, type ReactNode } from 'react'
import { Button } from '@heroui/react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { api, errorMessage, isUnauthorized } from './api'
import { readGuestSession } from './guestSession'
import './AdminPages.css'
import './GuestDashboard.css'

const destinations = [
  { name: 'Challenges', path: '/app/challenges', detail: 'Earn credits together', icon: '✦' },
  { name: 'Menu', path: '/app/menu', detail: 'See what’s brewing', icon: '☕' },
  { name: 'Orders', path: '/app/orders', detail: 'Your cafe orders', icon: '▤' },
  { name: 'Photos', path: '/app/photos', detail: 'Challenge photo gallery', icon: '▧' },
  { name: 'Metrics', path: '/app/metrics', detail: 'Explore the gathering', icon: '◈' },
] as const

export function GuestShell({ children }: { children: ReactNode }) {
  return <div className="participant-page">
    <header className="participant-header"><Link to="/" className="admin-brand"><span className="admin-brand-mark" aria-hidden="true">☕</span><span>Cafe Contigo</span></Link><span className="participant-header-label">Guest space</span></header>
    <main className="participant-main">{children}</main>
    <footer className="participant-footer"><nav aria-label="Guest navigation">
      <Link to="/app/dashboard">Dashboard</Link>
      {destinations.map((destination) => <Link key={destination.path} to={destination.path}>{destination.name}</Link>)}
    </nav><span>Make room for good company.</span></footer>
  </div>
}

export function GuestDashboardPage() {
  const [session] = useState(readGuestSession)
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const navigate = useNavigate()
  const context = useQuery({
    queryKey: ['participant', 'context', session?.sessionID],
    queryFn: () => api.getParticipantContext(session!.sessionID),
    enabled: Boolean(session), retry: false,
    refetchInterval: visible ? 5000 : false, refetchIntervalInBackground: false,
  })
  const { refetch } = context
  const activeOrders = useQuery({
    queryKey: ['participant', 'orders', session?.sessionID, 'active'],
    queryFn: () => api.listMyOrders(session!.sessionID, true),
    enabled: Boolean(session) && context.isSuccess,
    retry: false, refetchInterval: visible ? 3000 : false, refetchIntervalInBackground: false,
  })
  const { refetch: refetchOrders } = activeOrders

  useEffect(() => {
    if (session && [context.error, activeOrders.error].some(isUnauthorized)) {
      void navigate({ to: '/s/$publicSlug', params: { publicSlug: session.publicSlug }, replace: true })
    }
  }, [activeOrders.error, context.error, navigate, session])

  useEffect(() => {
    const refreshWhenVisible = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      if (nowVisible && session) {
        void refetch()
        if (context.isSuccess) void refetchOrders()
      }
    }
    document.addEventListener('visibilitychange', refreshWhenVisible)
    return () => document.removeEventListener('visibilitychange', refreshWhenVisible)
  }, [context.isSuccess, refetch, refetchOrders, session])

  if (!session) return <GuestShell><section className="participant-state"><p className="eyebrow">Your cafe</p><h1>Open your invitation link</h1><p>We couldn’t find a saved cafe on this browser. Open the link from your host to join.</p><Link to="/" className="participant-action">Go to Cafe Contigo</Link></section></GuestShell>
  if (context.isPending) return <GuestShell><section className="participant-state" role="status"><p className="eyebrow">Your cafe</p><h1>Setting your table…</h1><p>Loading your place in this cafe.</p></section></GuestShell>
  if (context.isError) return <GuestShell><section className="participant-state"><p className="eyebrow">Your cafe</p><h1>{isUnauthorized(context.error) ? 'Your place needs checking' : 'We couldn’t load your dashboard'}</h1><p>{isUnauthorized(context.error) ? 'Returning to your cafe link…' : errorMessage(context.error)}</p><Link to="/s/$publicSlug" params={{ publicSlug: session.publicSlug }} className="participant-action">Back to join page</Link>{!isUnauthorized(context.error) && <Button variant="secondary" onPress={() => void refetch()}>Try again</Button>}</section></GuestShell>

  const { session: cafe, participant, balance } = context.data
  const activeList = activeOrders.data?.filter((order) => order.status === 'PLACED' || order.status === 'IN_PROGRESS')
  const activeOrderCount = activeList?.length ?? context.data.activeOrderCount
  return <GuestShell>
    <div className="participant-kicker"><span className="eyebrow">Your cafe</span><span className={`state-badge state-badge--${cafe.state.toLowerCase()}`}>{cafe.state.toLowerCase()}</span></div>
    <section className="participant-hero"><div><h1>{cafe.name}</h1><p>Welcome, <strong>{participant.displayName}</strong>. Pull up a chair.</p></div><span className="participant-hero-mark" aria-hidden="true">☕</span></section>
    <section className="participant-summary" aria-label="Your cafe summary">
      <div className="participant-stat participant-stat--balance"><span className="participant-stat-label">Your balance</span><strong>{balance}</strong><span>credits</span></div>
      <div className="participant-stat"><span className="participant-stat-label">Active orders</span><strong>{activeOrderCount}</strong><span>{activeOrderCount === 0 ? 'Nothing in the queue yet' : 'In the queue'}</span></div>
    </section>
    {activeOrders.isError && !isUnauthorized(activeOrders.error) && <p className="participant-orders-error">Couldn’t refresh your active orders: {errorMessage(activeOrders.error)} <Button variant="secondary" onPress={() => void activeOrders.refetch()}>Try again</Button></p>}
    {activeOrderCount > 0 && <section className="participant-active-orders" aria-label="Your active orders"><div className="participant-active-heading"><h2>In the queue</h2><Link to="/app/orders">All orders →</Link></div>
      {activeOrders.isPending && <p role="status">Loading your orders…</p>}
      {activeList && <div className="participant-active-list">{activeList.map((order) => <Link key={order.id} to="/app/orders" className="participant-active-card"><strong>Order #{order.queuePosition}</strong><span>{order.items.map((item) => `${item.quantity} × ${item.menuItemName}`).join(', ')}</span><small>{order.status.toLowerCase().replace('_', ' ')} · {order.totalAmount} credits</small></Link>)}</div>}
    </section>}
    <section className="participant-explore"><div><p className="eyebrow">Explore together</p><h2>Explore your cafe</h2></div><div className="participant-destinations">{destinations.map((destination) => <Link key={destination.path} to={destination.path} className="participant-destination"><span className="participant-destination-icon" aria-hidden="true">{destination.icon}</span><span><strong>{destination.name}</strong><small>{destination.detail}{destination.name === 'Metrics' ? ' · Coming soon' : ''}</small></span><span aria-hidden="true">→</span></Link>)}</div></section>
  </GuestShell>
}

export function GuestFeaturePage({ feature }: { feature: string }) {
  return <GuestShell><section className="participant-state"><p className="eyebrow">Cafe Contigo</p><h1>{feature} are coming soon</h1><p>This part of your cafe is still being prepared.</p><Link to="/app/dashboard" className="participant-action">Back to dashboard</Link></section></GuestShell>
}
