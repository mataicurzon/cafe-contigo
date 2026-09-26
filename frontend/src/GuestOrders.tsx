import { useEffect, useState } from 'react'
import { Button } from '@heroui/react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { api, errorMessage, isUnauthorized, type MyOrder } from './api'
import { GuestShell } from './GuestDashboard'
import { readGuestSession } from './guestSession'
import './GuestOrders.css'

const active = (order: MyOrder) => ['PLACED', 'IN_PROGRESS'].includes(order.status)
const credits = (amount: number) => `${amount} ${amount === 1 ? 'credit' : 'credits'}`
const progress: Record<MyOrder['status'], string> = {
  PLACED: 'In the queue',
  IN_PROGRESS: 'Being prepared',
  READY: 'Ready to collect',
  CANCELLED: 'Cancelled',
}

export function OrderCard({ order }: { order: MyOrder }) {
  return <article className="guest-order-card">
    <div className="guest-order-card-heading"><h3>Order #{order.queuePosition}</h3><span className={`state-badge guest-order-status--${order.status.toLowerCase()}`}>{order.status.toLowerCase().replace('_', ' ')}</span></div>
    <p className="guest-order-progress">{progress[order.status]}</p>
    <p>Placed {new Date(order.placedAt).toLocaleString()}</p>
    <ul>{order.items.map((item, index) => <li key={index}><strong>{item.quantity} × {item.menuItemName}</strong><span>{Object.entries(item.customizations ?? {}).map(([name, value]) => `${name}: ${value}`).join(' · ')}</span></li>)}</ul>
    <p className="guest-order-card-total">Total charged: <strong>{credits(order.totalAmount)}</strong></p>
  </article>
}

export function GuestOrdersPage() {
  const [session] = useState(readGuestSession)
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const orders = useQuery({
    queryKey: ['participant', 'orders', session?.sessionID, 'all'],
    queryFn: () => api.listMyOrders(session!.sessionID), enabled: Boolean(session), retry: false,
    refetchInterval: visible ? 3000 : false, refetchIntervalInBackground: false,
  })
  const { refetch } = orders

  useEffect(() => {
    if (session && orders.data) {
      queryClient.setQueryData(['participant', 'orders', session.sessionID, 'active'], orders.data.filter(active))
    }
  }, [orders.data, queryClient, session])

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
    if (session && isUnauthorized(orders.error)) void navigate({ to: '/s/$publicSlug', params: { publicSlug: session.publicSlug }, replace: true })
  }, [navigate, orders.error, session])

  if (!session) return <GuestShell><section className="participant-state"><h1>Open your invitation link</h1><p>We couldn’t find a saved cafe on this browser. Open the link from your host to join.</p><Link to="/" className="participant-action">Go to Cafe Contigo</Link></section></GuestShell>
  if (orders.isPending) return <GuestShell><section className="participant-state" role="status"><h1>Loading your orders…</h1></section></GuestShell>
  if (isUnauthorized(orders.error)) return <GuestShell><section className="participant-state"><h1>Returning to your cafe link…</h1></section></GuestShell>
  if (orders.isError && !orders.data) return <GuestShell><section className="participant-state"><h1>We couldn’t load your orders</h1><p>{errorMessage(orders.error)}</p><Button onPress={() => void refetch()}>Try again</Button></section></GuestShell>

  const orderList = orders.data ?? []
  const activeOrders = orderList.filter(active)
  const recentOrders = orderList.filter((order) => !active(order))
  return <GuestShell>
    <div className="guest-orders-heading"><p className="eyebrow">Your cafe</p><h1>Orders</h1><p>Your active orders and recent history.</p></div>
    {orders.isError && <p className="guest-orders-refresh-error" role="alert">Couldn’t refresh your orders: {errorMessage(orders.error)} <Button variant="secondary" onPress={() => void refetch()}>Try again</Button></p>}
    {orderList.length === 0 ? <section className="participant-state"><h2>No orders yet</h2><p>Browse the menu when you’re ready to order.</p><Link to="/app/menu" className="participant-action">Browse menu</Link></section> : <div className="guest-order-sections">
      <section aria-label="Active orders"><h2>Active orders</h2>{activeOrders.length ? <div className="guest-order-list">{activeOrders.map((order) => <OrderCard key={order.id} order={order} />)}</div> : <p>No active orders.</p>}</section>
      {recentOrders.length > 0 && <section aria-label="Recent orders"><h2>Recent orders</h2><div className="guest-order-list">{recentOrders.map((order) => <OrderCard key={order.id} order={order} />)}</div></section>}
    </div>}
  </GuestShell>
}
