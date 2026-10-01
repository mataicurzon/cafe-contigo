import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createAppRouter } from './routeTree'
import type { AdminOrder, Session } from './api'

const sessionID = '11111111-1111-1111-1111-111111111111'
const listPath = `/api/admin/sessions/${sessionID}/orders`
const placed: AdminOrder = {
  id: '22222222-2222-2222-2222-222222222222', participant: { id: 'guest-1', displayName: 'Alex' },
  status: 'PLACED', totalAmount: 12, queuePosition: 3, note: 'Less sweet',
  placedAt: '2026-09-25T12:00:00Z', inProgressAt: null, readyAt: null, cancelledAt: null, updatedAt: '2026-09-25T12:00:00Z',
  items: [{ menuItemName: 'Latte', unitPriceAmount: 6, quantity: 2, customizations: { milk: 'oat' } }],
}
const inProgress: AdminOrder = { ...placed, id: '33333333-3333-3333-3333-333333333333', participant: { id: 'guest-2', displayName: 'Sam' }, status: 'IN_PROGRESS', queuePosition: 4, note: '', inProgressAt: '2026-09-25T12:02:00Z' }
const session: Session = {
  id: sessionID, name: 'Sunday Cafe', description: '', publicSlug: 'sunday-cafe', state: 'OPEN',
  startsAt: null, endsAt: null, openedAt: null, closedAt: null,
  createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
}

type Reply = { status?: number; body?: unknown }
let requests: Array<{ path: string; method: string; body: unknown }>
let reply: (path: string, method: string, body: unknown) => Reply | Promise<Reply>

function page(path = `/admin/sessions/${sessionID}/queue`) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return router
}

beforeEach(() => {
  requests = []
  reply = () => ({ status: 404, body: { error: { message: 'Not found' } } })
  vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => {
    const path = input
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) as unknown : null
    requests.push({ path, method, body })
    expect(init?.credentials).toBe('include')
    const result = await reply(path, method, body)
    return new Response(result.body === undefined ? null : JSON.stringify(result.body), {
      status: result.status ?? 200,
      headers: result.body === undefined ? undefined : { 'Content-Type': 'application/json' },
    })
  }))
})

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('links from the session, shows snapshots, advances and cancels orders with confirmation', async () => {
  const user = userEvent.setup()
  let list = [placed, inProgress]
  reply = (path, method, body) => {
    if (path === `/api/admin/sessions/${sessionID}`) return { body: session }
    if (path === listPath && method === 'GET') return { body: list.filter((order) => order.status === 'PLACED' || order.status === 'IN_PROGRESS') }
    if (path.endsWith('/status') && method === 'PATCH') {
      const orderID = path.split('/').at(-2)
      const status = (body as { status: AdminOrder['status'] }).status
      list = list.map((order) => order.id === orderID ? { ...order, status } : order)
      return { body: { ...list.find((order) => order.id === orderID), participantID: placed.participant.id } }
    }
    return { status: 404 }
  }
  vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
  const router = page(`/admin/sessions/${sessionID}`)
  await user.click(await screen.findByRole('link', { name: 'Order queue →' }))
  expect(router.state.location.pathname).toBe(`/admin/sessions/${sessionID}/queue`)
  const queue = await screen.findByRole('region', { name: 'Active order queue' })
  const cards = within(queue).getAllByRole('article')
  expect(cards).toHaveLength(2)
  expect(within(cards[0]).getByText('Alex')).toBeInTheDocument()
  expect(within(cards[0]).getByText('2 × Latte')).toBeInTheDocument()
  expect(within(cards[0]).getByText('6 credits each')).toBeInTheDocument()
  expect(within(cards[0]).getByText('Total charged: 12 credits')).toBeInTheDocument()
  expect(within(cards[0]).getByText('milk: oat')).toBeInTheDocument()
  expect(within(cards[0]).getByText(/Less sweet/)).toBeInTheDocument()
  expect(cards[0].querySelector('time')).toHaveAttribute('datetime', placed.placedAt)
  await user.click(within(cards[0]).getByRole('button', { name: 'Start order' }))
  expect(await within(cards[0]).findByRole('button', { name: 'Mark ready' })).toBeInTheDocument()
  expect(requests.find((request) => request.method === 'PATCH')?.body).toEqual({ status: 'IN_PROGRESS' })
  await user.click(within(cards[0]).getByRole('button', { name: 'Mark ready' }))
  await waitFor(() => expect(screen.queryByRole('article', { name: /Order #3 for Alex/ })).not.toBeInTheDocument())
  const sam = screen.getByRole('article', { name: 'Order #4 for Sam' })
  await user.click(within(sam).getByRole('button', { name: 'Cancel order' }))
  expect(requests.filter((request) => request.method === 'PATCH')).toHaveLength(2)
  await user.click(within(sam).getByRole('button', { name: 'Cancel order' }))
  expect(await screen.findByRole('heading', { name: 'No active orders' })).toBeInTheDocument()
  expect(requests.filter((request) => request.method === 'PATCH').map((request) => request.body)).toEqual([{ status: 'IN_PROGRESS' }, { status: 'READY' }, { status: 'CANCELLED' }])
})

it('polls while visible, notices new orders, pauses when hidden, and refreshes on return', async () => {
  let list: AdminOrder[] = []
  reply = (path) => path === listPath ? { body: list } : { status: 404 }
  const visibility = vi.spyOn(document, 'visibilityState', 'get')
  visibility.mockReturnValue('visible')
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  page()
  expect(await screen.findByRole('heading', { name: 'No active orders' })).toBeInTheDocument()
  list = [placed]
  await act(async () => { await vi.advanceTimersByTimeAsync(2000) })
  expect(await screen.findByRole('article', { name: 'Order #3 for Alex' })).toBeInTheDocument()
  const fetched = requests.filter((request) => request.path === listPath).length
  visibility.mockReturnValue('hidden')
  fireEvent(document, new Event('visibilitychange'))
  await act(async () => { await vi.advanceTimersByTimeAsync(4000) })
  expect(requests.filter((request) => request.path === listPath)).toHaveLength(fetched)
  list = [placed, inProgress]
  visibility.mockReturnValue('visible')
  fireEvent(document, new Event('visibilitychange'))
  expect(await screen.findByRole('article', { name: 'Order #4 for Sam' })).toBeInTheDocument()
})

it('keeps the queue after a failed transition and prevents duplicate submissions', async () => {
  const user = userEvent.setup()
  let finish!: (value: Reply) => void
  let patchCount = 0
  reply = (path, method) => {
    if (path === listPath) return { body: [placed] }
    if (method === 'PATCH') {
      patchCount++
      return new Promise<Reply>((resolve) => { finish = resolve })
    }
    return { status: 404 }
  }
  page()
  const card = await screen.findByRole('article', { name: 'Order #3 for Alex' })
  await user.click(within(card).getByRole('button', { name: 'Start order' }))
  expect(within(card).getByRole('button', { name: 'Updating…' })).toBeDisabled()
  expect(within(card).getByRole('button', { name: 'Cancel order' })).toBeDisabled()
  expect(patchCount).toBe(1)
  await act(async () => finish({ status: 409, body: { error: { message: 'Order status changed' } } }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Order status changed')
  expect(screen.getByRole('article', { name: 'Order #3 for Alex' })).toBeInTheDocument()
  expect(within(card).getByRole('button', { name: 'Start order' })).toBeEnabled()
})

it('keeps loaded orders visible if a later refresh fails', async () => {
  const user = userEvent.setup()
  let failed = false
  reply = (path) => path === listPath ? failed
    ? { status: 503, body: { error: { message: 'Queue temporarily unavailable' } } }
    : { body: [placed] }
    : { status: 404 }
  page()
  expect(await screen.findByRole('article', { name: 'Order #3 for Alex' })).toBeInTheDocument()
  failed = true
  await user.click(screen.getByRole('button', { name: 'Refresh now' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Queue temporarily unavailable')
  expect(screen.getByRole('article', { name: 'Order #3 for Alex' })).toBeInTheDocument()
})

it('shows loading and list errors, retries, and redirects when admin access expires', async () => {
  const user = userEvent.setup()
  let failed = true
  reply = (path) => path === listPath ? failed
    ? { status: 500, body: { error: { message: 'Queue unavailable' } } }
    : { body: [] }
    : { status: 404 }
  page()
  expect(await screen.findByText('Queue unavailable')).toBeInTheDocument()
  failed = false
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('heading', { name: 'No active orders' })).toBeInTheDocument()
  reply = (path) => path === listPath ? { status: 401, body: { error: { message: 'Admin authentication required' } } } : { status: 404 }
  await user.click(screen.getByRole('button', { name: 'Refresh now' }))
  await waitFor(() => expect(screen.getByRole('heading', { name: 'Host sign in' })).toBeInTheDocument())
})

it('updates wait time through the four- and eight-minute thresholds even when refresh fails', async () => {
  let now = Date.parse(placed.placedAt) + 239_000
  vi.spyOn(Date, 'now').mockImplementation(() => now)
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  let failed = false
  reply = (path) => path === listPath ? failed
    ? { status: 503, body: { error: { message: 'Offline' } } }
    : { body: [placed] } : { status: 404 }
  page()
  const card = await screen.findByRole('article', { name: 'Order #3 for Alex' })
  expect(card).toHaveAttribute('data-urgency', 'fresh')
  expect(within(card).getByLabelText('Wait time 3:59')).toBeInTheDocument()
  now += 1000
  await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
  expect(card).toHaveAttribute('data-urgency', 'watch')
  expect(within(card).getByLabelText('Wait time 4:00')).toBeInTheDocument()
  failed = true
  now = Date.parse(placed.placedAt) + 480_000
  await act(async () => { await vi.advanceTimersByTimeAsync(2000) })
  expect(card).toHaveAttribute('data-urgency', 'late')
  expect(within(card).getByLabelText('Wait time 8:00')).toBeInTheDocument()
  expect(within(card).getByText('Prioritize')).toBeInTheDocument()
  expect(await screen.findByRole('alert')).toHaveTextContent('Offline')
})

it('orders tickets oldest first and keeps all session tools accessible on the queue page', async () => {
  const newer = { ...inProgress, placedAt: '2026-09-25T12:05:00Z' }
  reply = (path) => path === listPath ? { body: [newer, placed] } : { status: 404 }
  page()
  const queue = await screen.findByRole('region', { name: 'Active order queue' })
  expect(within(queue).getAllByRole('article').map((card) => card.getAttribute('aria-label'))).toEqual(['Order #3 for Alex', 'Order #4 for Sam'])
  const navigation = screen.getByRole('navigation', { name: 'Session management' })
  expect(within(navigation).getAllByRole('link')).toHaveLength(7)
  expect(within(navigation).getByRole('link', { name: 'Order queue →' })).toHaveAttribute('aria-current', 'page')
  expect(within(navigation).getByRole('link', { name: 'Manage menu →' })).toHaveAttribute('href', `/admin/sessions/${sessionID}/menu`)
})
