import { useEffect, useMemo, useState, type CSSProperties } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Card } from '@heroui/react'
import { useParams } from '@tanstack/react-router'
import { api, errorMessage, isUnauthorized, type AdminOrder, type OrderStatus } from './api'
import { AdminLayout, LoadError, Loading, Notice } from './AdminPages'
import './AdminQueue.css'

const activeQueue = (order: AdminOrder) => order.status === 'PLACED' || order.status === 'IN_PROGRESS'
function queueAge(placedAt: string, now: number) {
  const placed = Date.parse(placedAt)
  if (!Number.isFinite(placed)) return { label: 'Time unavailable', urgency: 'unknown', hue: 145 }
  const seconds = Math.max(0, Math.floor((now - placed) / 1000))
  return {
    label: `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`,
    urgency: seconds >= 480 ? 'late' : seconds >= 240 ? 'watch' : 'fresh',
    hue: 145 - Math.min(seconds / 480, 1) * 120,
  }
}
const orderTime = (value: string) => new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })

export function AdminQueuePage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId/queue' })
  const queryClient = useQueryClient()
  const queryKey = useMemo(() => ['admin', 'orders', sessionId, 'active'], [sessionId])
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const [actionError, setActionError] = useState('')
  const [now, setNow] = useState(Date.now)

  useEffect(() => {
    const onVisibilityChange = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      setNow(Date.now())
      if (nowVisible) void queryClient.invalidateQueries({ queryKey })
    }
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () => document.removeEventListener('visibilitychange', onVisibilityChange)
  }, [queryClient, queryKey])

  useEffect(() => {
    if (!visible) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [visible])

  const orders = useQuery({
    queryKey,
    queryFn: () => api.listAdminOrders(sessionId),
    refetchInterval: visible ? 2000 : false,
    retry: false,
  })
  const transition = useMutation({
    mutationFn: ({ orderID, status }: { orderID: string; status: OrderStatus }) => api.updateAdminOrderStatus(sessionId, orderID, status),
    onSuccess: async (updated) => {
      await queryClient.cancelQueries({ queryKey })
      queryClient.setQueryData<AdminOrder[]>(queryKey, (current) => current?.map((order) => order.id === updated.id
        ? { ...order, status: updated.status, inProgressAt: updated.inProgressAt, readyAt: updated.readyAt, cancelledAt: updated.cancelledAt, updatedAt: updated.updatedAt }
        : order).filter(activeQueue))
      await queryClient.invalidateQueries({ queryKey })
    },
    onError: (error) => setActionError(errorMessage(error)),
  })

  function changeStatus(order: AdminOrder, status: OrderStatus) {
    if (transition.isPending) return
    if (status === 'CANCELLED' && !window.confirm(`Cancel order #${order.queuePosition} for ${order.participant.displayName}? This does not refund the order.`)) return
    setActionError('')
    transition.mutate({ orderID: order.id, status })
  }

  const listedOrders = orders.data?.filter(activeQueue).sort((a, b) => Date.parse(a.placedAt) - Date.parse(b.placedAt) || a.queuePosition - b.queuePosition)
  const overdue = listedOrders?.filter((order) => queueAge(order.placedAt, now).urgency === 'late').length ?? 0
  return <AdminLayout className="admin-queue-page">
    <div className="page-heading queue-heading"><div><p className="eyebrow">Barista workspace</p><h1>Order queue</h1><p>Oldest orders first. Keep good things moving.</p></div><Button variant="secondary" onPress={() => void orders.refetch()} isDisabled={orders.isFetching}>{orders.isFetching ? 'Refreshing…' : 'Refresh now'}</Button></div>
    <div className="queue-overview" aria-label="Queue overview"><div><strong>{listedOrders?.filter((order) => order.status === 'PLACED').length ?? 0}</strong><span>Waiting</span></div><div><strong>{listedOrders?.filter((order) => order.status === 'IN_PROGRESS').length ?? 0}</strong><span>Preparing</span></div><div data-overdue={overdue > 0}><strong>{overdue}</strong><span>8+ minutes</span></div><p className="queue-live"><span aria-hidden="true" />{visible ? 'Live · updates every 2 seconds' : 'Updates paused'}</p></div>
    <div className="queue-legend" aria-label="Wait time colors"><span className="queue-legend-fresh">Under 4 min</span><span className="queue-legend-watch">4–8 min</span><span className="queue-legend-late">8+ min · prioritize</span></div>
    {actionError && !isUnauthorized(transition.error) && <Notice>{actionError}</Notice>}
    {orders.isPending ? <Loading label="Loading order queue…" /> : !orders.data && orders.isError ? <LoadError error={orders.error} retry={() => void orders.refetch()} /> : <>
      {orders.isError && !isUnauthorized(orders.error) && <div className="queue-refresh-error" role="alert">Couldn’t refresh the queue: {errorMessage(orders.error)} <Button variant="secondary" size="sm" onPress={() => void orders.refetch()}>Try again</Button></div>}
      {!listedOrders?.length ? <section className="empty-panel"><h2>No active orders</h2><p>New orders will appear here as guests place them.</p></section> : <section className="queue-list" aria-label="Active order queue">{listedOrders.map((order) => {
        const age = queueAge(order.placedAt, now)
        return <Card role="article" className="queue-card" key={order.id} data-urgency={age.urgency} style={{ '--queue-age-hue': age.hue } as CSSProperties} aria-label={`Order #${order.queuePosition} for ${order.participant.displayName}`}>
        <div className="queue-wait"><span>{age.urgency === 'late' ? 'Prioritize' : age.urgency === 'watch' ? 'Watch time' : age.urgency === 'unknown' ? 'Check time' : 'On track'}</span><strong aria-label={`Wait time ${age.label}`}>{age.label}</strong></div>
        <Card.Header className="queue-card-head"><div><p className="queue-position">Order #{order.queuePosition}</p><h2>{order.participant.displayName}</h2></div><span className={`state-badge queue-status queue-status--${order.status.toLowerCase()}`}>{order.status === 'PLACED' ? 'Placed' : 'In progress'}</span></Card.Header>
        <Card.Content>
        <p className="queue-placed">Placed <time dateTime={order.placedAt}>{orderTime(order.placedAt)}</time></p>
        <ul className="queue-items">{order.items.map((item, index) => <li key={index}><div className="queue-item-main"><strong>{item.quantity} × {item.menuItemName}</strong><span>{item.unitPriceAmount} credits each</span></div>{Object.entries(item.customizations ?? {}).length > 0 && <span>{Object.entries(item.customizations).map(([name, value]) => `${name}: ${value}`).join(' · ')}</span>}</li>)}</ul>
        <p className="queue-total">Total charged: {order.totalAmount} credits</p>
        {order.note && <p className="queue-note"><strong>Note:</strong> {order.note}</p>}
        </Card.Content>
        <Card.Footer className="queue-actions"><Button variant="primary" onPress={() => changeStatus(order, order.status === 'PLACED' ? 'IN_PROGRESS' : 'READY')} isDisabled={transition.isPending}>{transition.isPending && transition.variables?.orderID === order.id ? 'Updating…' : order.status === 'PLACED' ? 'Start order' : 'Mark ready'}</Button><Button variant="secondary" onPress={() => changeStatus(order, 'CANCELLED')} isDisabled={transition.isPending}>Cancel order</Button></Card.Footer>
      </Card>})}</section>}
    </>}
  </AdminLayout>
}
