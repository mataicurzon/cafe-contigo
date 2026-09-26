import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@heroui/react'
import { Link, useParams } from '@tanstack/react-router'
import { api, errorMessage, isUnauthorized, type AdminOrder, type OrderStatus } from './api'
import { AdminLayout, LoadError, Loading, Notice } from './AdminPages'
import './AdminQueue.css'

const activeQueue = (order: AdminOrder) => order.status === 'PLACED' || order.status === 'IN_PROGRESS'
const orderTime = (value: string) => new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })

export function AdminQueuePage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId/queue' })
  const queryClient = useQueryClient()
  const queryKey = useMemo(() => ['admin', 'orders', sessionId, 'active'], [sessionId])
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  const [actionError, setActionError] = useState('')

  useEffect(() => {
    const onVisibilityChange = () => {
      const nowVisible = document.visibilityState !== 'hidden'
      setVisible(nowVisible)
      if (nowVisible) void queryClient.invalidateQueries({ queryKey })
    }
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () => document.removeEventListener('visibilitychange', onVisibilityChange)
  }, [queryClient, queryKey])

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

  const listedOrders = orders.data?.filter(activeQueue)
  return <AdminLayout>
    <Link to="/admin/sessions/$sessionId" params={{ sessionId }} className="back-link">← Session details</Link>
    <div className="page-heading queue-heading"><div><p className="eyebrow">Barista workspace</p><h1>Order queue</h1><p>New orders appear automatically while this page is visible.</p></div><Button variant="secondary" onPress={() => void orders.refetch()} isDisabled={orders.isFetching}>{orders.isFetching ? 'Refreshing…' : 'Refresh now'}</Button></div>
    {actionError && !isUnauthorized(transition.error) && <Notice>{actionError}</Notice>}
    {orders.isPending ? <Loading label="Loading order queue…" /> : !orders.data && orders.isError ? <LoadError error={orders.error} retry={() => void orders.refetch()} /> : <>
      {orders.isError && !isUnauthorized(orders.error) && <div className="queue-refresh-error" role="alert">Couldn’t refresh the queue: {errorMessage(orders.error)} <Button variant="secondary" size="sm" onPress={() => void orders.refetch()}>Try again</Button></div>}
      {!listedOrders?.length ? <section className="empty-panel"><h2>No active orders</h2><p>New orders will appear here as guests place them.</p></section> : <section className="queue-list" aria-label="Active order queue">{listedOrders.map((order) => <article className="queue-card" key={order.id} aria-label={`Order #${order.queuePosition} for ${order.participant.displayName}`}>
        <div className="queue-card-head"><div><p className="queue-position">Order #{order.queuePosition}</p><h2>{order.participant.displayName}</h2></div><span className={`state-badge queue-status queue-status--${order.status.toLowerCase()}`}>{order.status === 'PLACED' ? 'Placed' : 'In progress'}</span></div>
        <p className="queue-placed">Placed <time dateTime={order.placedAt}>{orderTime(order.placedAt)}</time></p>
        <ul className="queue-items">{order.items.map((item, index) => <li key={index}><div className="queue-item-main"><strong>{item.quantity} × {item.menuItemName}</strong><span>{item.unitPriceAmount} credits each</span></div>{Object.entries(item.customizations ?? {}).length > 0 && <span>{Object.entries(item.customizations).map(([name, value]) => `${name}: ${value}`).join(' · ')}</span>}</li>)}</ul>
        <p className="queue-total">Total charged: {order.totalAmount} credits</p>
        {order.note && <p className="queue-note"><strong>Note:</strong> {order.note}</p>}
        <div className="queue-actions"><Button variant="primary" onPress={() => changeStatus(order, order.status === 'PLACED' ? 'IN_PROGRESS' : 'READY')} isDisabled={transition.isPending}>{transition.isPending && transition.variables?.orderID === order.id ? 'Updating…' : order.status === 'PLACED' ? 'Start order' : 'Mark ready'}</Button><Button variant="secondary" onPress={() => changeStatus(order, 'CANCELLED')} isDisabled={transition.isPending}>Cancel order</Button></div>
      </article>)}</section>}
    </>}
  </AdminLayout>
}
