import { useEffect, useState, type ReactNode } from 'react'
import { Button } from '@heroui/react'
import { Link, useLocation, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { QRCodeSVG } from 'qrcode.react'
import { api, errorMessage, isUnauthorized } from './api'
import { guestSessionChangedEvent, readGuestSession } from './guestSession'
import './AdminPages.css'
import './GuestDashboard.css'

// Currently hard coded. Attach the Venmo URL to the associated cafe session and
// return it in participant context so each session can have a different Venmo link.
const venmoURL = 'https://venmo.com/u/Matai-Curzon'

const destinations = [
  { name: 'Challenges', path: '/app/challenges', icon: 'challenges' },
  { name: 'Menu', path: '/app/menu', icon: 'menu' },
  { name: 'You', path: '/app/dashboard', icon: 'you' },
  { name: 'Orders', path: '/app/orders', icon: 'orders' },
  { name: 'Metrics', path: '/app/metrics', icon: 'metrics' },
] as const

function NavigationIcon({ name }: { name: typeof destinations[number]['icon'] }) {
  const paths = {
    challenges: <><path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2L12 17.3l-5.6 2.9 1.1-6.2L3 9.6l6.2-.9Z" /></>,
    menu: <><path d="M4 5h12v8a6 6 0 0 1-12 0Z" /><path d="M16 6h2a3 3 0 0 1 0 6h-2M3 21h15" /></>,
    you: <><circle cx="12" cy="8" r="4" /><path d="M4 21v-2a8 8 0 0 1 16 0v2" /></>,
    orders: <><path d="M6 3h12v18l-3-2-3 2-3-2-3 2Z" /><path d="M9 8h6M9 12h6" /></>,
    metrics: <><path d="M4 20V10M12 20V4M20 20v-7" /></>,
  }
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{paths[name]}</svg>
}

export function GuestShell({ children }: { children: ReactNode }) {
  const [session, setSession] = useState(readGuestSession)
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const pathname = useLocation({ select: (location) => location.pathname })
  const context = useQuery({
    queryKey: ['participant', 'context', session?.sessionID],
    queryFn: () => api.getParticipantContext(session!.sessionID),
    enabled: Boolean(session), retry: false, refetchOnMount: false,
    refetchInterval: visible ? 5000 : false, refetchIntervalInBackground: false,
  })
  const { refetch } = context
  useEffect(() => {
    const updateSession = () => setSession(readGuestSession())
    const updateVisibility = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      if (nowVisible && session) void refetch()
    }
    window.addEventListener(guestSessionChangedEvent, updateSession)
    window.addEventListener('storage', updateSession)
    document.addEventListener('visibilitychange', updateVisibility)
    return () => {
      window.removeEventListener(guestSessionChangedEvent, updateSession)
      window.removeEventListener('storage', updateSession)
      document.removeEventListener('visibilitychange', updateVisibility)
    }
  }, [refetch, session])
  const state = context.data?.session?.state
  return <div className="participant-page">
    <header className="participant-header"><Link to={session ? '/app/dashboard' : '/'} className="admin-brand"><span className="admin-brand-mark" aria-hidden="true">☕</span><span>Cafe Contigo</span></Link>{state && <span className={`state-badge state-badge--${state.toLowerCase()}`}>{state.toLowerCase()}</span>}</header>
    <main className="participant-main">{children}</main>
    <nav className="participant-taskbar" aria-label="Guest navigation">
      {destinations.map((destination) => {
        const active = pathname === destination.path || pathname.startsWith(`${destination.path}/`) || (destination.name === 'Menu' && pathname === '/app/checkout')
        return <Link key={destination.path} to={destination.path} aria-current={active ? 'page' : undefined} className={active ? 'is-active' : undefined}><NavigationIcon name={destination.icon} /><span>{destination.name}</span></Link>
      })}
    </nav>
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

  if (!session) return <GuestShell><section className="participant-state"><h1>Open your invitation link</h1><p>We couldn’t find a saved cafe on this browser. Open the link from your host to join.</p><Link to="/" className="participant-action">Go to Cafe Contigo</Link></section></GuestShell>
  if (context.isPending) return <GuestShell><section className="participant-state" role="status"><h1>Setting your table…</h1><p>Loading your place in this cafe.</p></section></GuestShell>
  if (context.isError) return <GuestShell><section className="participant-state"><h1>{isUnauthorized(context.error) ? 'Your place needs checking' : 'We couldn’t load your dashboard'}</h1><p>{isUnauthorized(context.error) ? 'Returning to your cafe link…' : errorMessage(context.error)}</p><Link to="/s/$publicSlug" params={{ publicSlug: session.publicSlug }} className="participant-action">Back to join page</Link>{!isUnauthorized(context.error) && <Button variant="secondary" onPress={() => void refetch()}>Try again</Button>}</section></GuestShell>

  const { session: cafe, participant, balance } = context.data
  const activeList = activeOrders.data?.filter((order) => order.status === 'PLACED' || order.status === 'IN_PROGRESS')
  const activeOrderCount = activeList?.length ?? context.data.activeOrderCount
  return <GuestShell>
    <section className="participant-hero"><div><p className="participant-greeting">Welcome,</p><h1>{participant.displayName}</h1><p className="participant-cafe">{cafe.name} · Get yappin.</p></div><span className="participant-hero-mark" aria-hidden="true">☕</span></section>
    <section className="participant-summary" aria-label="Your cafe summary">
      <div className="participant-stat participant-stat--balance"><span className="participant-stat-label">Your balance</span><strong>{balance}</strong><span>credits</span></div>
      <div className="participant-stat"><span className="participant-stat-label">Active orders</span><strong>{activeOrderCount}</strong><span>{activeOrderCount === 0 ? 'Nothing in the queue yet' : 'In the queue'}</span></div>
    </section>
    {activeOrders.isError && !isUnauthorized(activeOrders.error) && <p className="participant-orders-error">Couldn’t refresh your active orders: {errorMessage(activeOrders.error)} <Button variant="secondary" onPress={() => void activeOrders.refetch()}>Try again</Button></p>}
    {activeOrderCount > 0 && <section className="participant-active-orders" aria-label="Your active orders"><div className="participant-active-heading"><h2>In the queue</h2></div>
      {activeOrders.isPending && <p role="status">Loading your orders…</p>}
      {activeList && <div className="participant-active-list">{activeList.map((order) => <article key={order.id} className="participant-active-card" aria-label={`Order #${order.queuePosition}`}><strong>Order #{order.queuePosition}</strong><span>{order.items.map((item) => `${item.quantity} × ${item.menuItemName}`).join(', ')}</span><small>{order.status.toLowerCase().replace('_', ' ')} · {order.totalAmount} credits</small></article>)}</div>}
    </section>}
    <section className="participant-support" aria-labelledby="participant-support-title">
      <div className="participant-support-copy">
        <h2 id="participant-support-title">Support the cafe</h2>
        <p>Want to chip in? Scan the code or open Venmo to send a little love. Contributions are completely optional.</p>
        <a className="participant-action" href={venmoURL} target="_blank" rel="noopener noreferrer">Open Venmo</a>
      </div>
      <figure className="participant-support-qr">
        <QRCodeSVG value={venmoURL} size={180} marginSize={4} level="M" role="img" aria-label="QR code for Matai Curzon’s Venmo profile" />
        <figcaption>@Matai-Curzon</figcaption>
      </figure>
    </section>
  </GuestShell>
}
