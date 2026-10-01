import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import { rememberGuestSession } from './guestSession'
import { readCart, writeCart } from './guestCart'
import type { MenuItem, MyOrder } from './api'

const sessionID = '11111111-1111-1111-1111-111111111111'
const latteID = '22222222-2222-2222-2222-222222222222'
const teaID = '33333333-3333-3333-3333-333333333333'
const contextPath = `/api/sessions/${sessionID}/me`
const menuPath = `/api/sessions/${sessionID}/menu`
const ordersPath = `/api/sessions/${sessionID}/orders`
const minePath = `${ordersPath}/mine`
const challengePath = `/api/sessions/${sessionID}/challenges`
const latte: MenuItem = {
  id: latteID, name: 'Latte', description: 'Steamed milk', priceAmount: 6, category: 'coffee', sortOrder: 0,
  isAvailable: true, optionSchema: { milk: ['whole', 'oat'] }, photoAssetID: null, createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
}
const tea: MenuItem = { ...latte, id: teaID, name: 'Tea', description: '', priceAmount: 2, category: 'tea', optionSchema: {} }
const placed: MyOrder = {
  id: 'order-1', status: 'PLACED', totalAmount: 14, queuePosition: 3, placedAt: '2026-09-25T12:00:00Z',
  items: [
    { menuItemName: 'Latte', unitPriceAmount: 6, quantity: 2, customizations: { milk: 'oat' } },
    { menuItemName: 'Tea', unitPriceAmount: 2, quantity: 1, customizations: {} },
  ],
}
type Reply = { status?: number; body: unknown }
let requests: Array<{ path: string; method: string; body: unknown }>
let reply: (path: string, method: string, body: unknown) => Reply | Promise<Reply>

function page(path: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router, queryClient }
}

function context(balance = 20, state = 'OPEN', activeOrderCount = 0) {
  return { session: { id: sessionID, name: 'Sunday Cafe', state }, participant: { id: 'guest-1', displayName: 'Alex' }, balance, activeOrderCount }
}

beforeEach(() => {
  window.localStorage.clear()
  window.sessionStorage.clear()
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 390 })
  requests = []
  reply = (path) => path === contextPath ? { body: context() } : path === menuPath ? { body: [latte, tea] } : path === minePath ? { body: [] } : { status: 404, body: { error: { message: 'Missing' } } }
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) as unknown : null
    requests.push({ path, method, body })
    expect(init?.credentials).toBe('include')
    const result = await reply(path, method, body)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('earns credits, checks out multiple lines, and finds the charged order and reduced balance without rejoining', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  let balance = 0
  let orders: MyOrder[] = []
  reply = (path, method) => {
    if (path === contextPath) return { body: context(balance, 'OPEN', orders.length) }
    if (path === menuPath) return { body: [latte, tea] }
    if (path === challengePath) return { body: [{ id: 'challenge-1', title: 'Say hello', description: '', rewardAmount: 20, evidenceType: 'NONE', repeatPolicy: 'ONCE_PER_PARTICIPANT', completed: balance > 0 }] }
    if (path === `${challengePath}/challenge-1/completions` && method === 'POST') { balance = 20; return { status: 201, body: { completion: { id: 'done-1', completedAt: placed.placedAt }, ledgerEntry: { id: 'credit-1', amount: 20 }, balance } } }
    if (path === ordersPath && method === 'POST') { balance = 6; orders = [placed]; return { status: 201, body: { order: { id: placed.id, status: placed.status, totalAmount: placed.totalAmount, queuePosition: placed.queuePosition, placedAt: placed.placedAt }, balance } } }
    if (path === minePath || path === `${minePath}?active=true`) return { body: orders }
    return { status: 404, body: { error: { message: 'Missing' } } }
  }
  const { router } = page('/app/challenges')
  await user.click(await screen.findByRole('link', { name: /Say hello/ }))
  await user.click(screen.getByRole('button', { name: 'Complete challenge' }))
  expect(await screen.findByText(/Your balance is 20/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Keep exploring' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'Menu' }))
  await user.click(await screen.findByRole('link', { name: /Latte/ }))
  await user.selectOptions(screen.getByLabelText('milk'), 'oat')
  await user.clear(screen.getByLabelText('Quantity'))
  await user.type(screen.getByLabelText('Quantity'), '2')
  await user.click(screen.getByRole('button', { name: 'Add to cart' }))
  await user.click(within(screen.getByRole('dialog', { name: 'Added to your cart' })).getByRole('button', { name: 'Continue adding to your order' }))
  await user.click(await screen.findByRole('link', { name: /Tea/ }))
  await user.click(screen.getByRole('button', { name: 'Add to cart' }))
  await user.click(within(screen.getByRole('dialog', { name: 'Added to your cart' })).getByRole('button', { name: 'Checkout' }))
  expect(await screen.findByText('Estimated total')).toBeInTheDocument()
  expect(screen.getByText('14 credits')).toBeInTheDocument()
  await user.type(screen.getByLabelText('Order note (optional)'), 'less sweet')
  await user.click(screen.getByRole('button', { name: 'Place order' }))
  expect(await screen.findByRole('heading', { name: 'Order placed!' })).toBeInTheDocument()
  expect(screen.getByText('Order #3')).toBeInTheDocument()
  expect(screen.getByText('Charged total').closest('div')!).toHaveTextContent('14 credits')
  expect(screen.getByText('Your balance').closest('div')!).toHaveTextContent('6 credits')
  expect(router.state.location.pathname).toBe('/app/menu')
  expect(readCart(sessionID).lines).toHaveLength(0)
  expect(requests.find((request) => request.path === ordersPath && request.method === 'POST')?.body).toEqual({
    items: [{ menuItemID: latteID, quantity: 2, customizations: { milk: 'oat' } }, { menuItemID: teaID, quantity: 1, customizations: {} }], note: 'less sweet',
  })
  await user.click(screen.getByRole('button', { name: 'View orders' }))
  expect(await screen.findByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  expect(screen.getByText('2 × Latte')).toBeInTheDocument()
  expect(within(screen.getByRole('heading', { name: 'Order #3' }).closest('article')!).getByText('milk: oat')).toBeInTheDocument()
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'You' }))
  expect(await screen.findByRole('heading', { name: 'Alex', level: 1 })).toBeInTheDocument()
  await waitFor(() => expect(within(screen.getByText('Your balance').closest('div')!).getByText('6')).toBeInTheDocument())
  expect(within(screen.getByText('Active orders').closest('div')!).getByText('1')).toBeInTheDocument()
  expect(await screen.findByRole('article', { name: 'Order #3' })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/app/dashboard')
})

it('prevents duplicate submission while the first placement is pending', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  writeCart(sessionID, { lines: [{ menuItemID: teaID, name: 'Tea', quantity: 1, customizations: {} }], note: '' })
  let release!: (response: Reply) => void
  reply = (path, method) => path === contextPath ? { body: context() } : path === menuPath ? { body: [tea] } : path === ordersPath && method === 'POST'
    ? new Promise<Reply>((resolve) => { release = resolve }) : { body: [] }
  page('/app/checkout')
  const button = await screen.findByRole('button', { name: 'Place order' })
  await user.click(button)
  expect(await screen.findByRole('button', { name: 'Placing order…' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Placing order…' }))
  expect(requests.filter((request) => request.path === ordersPath && request.method === 'POST')).toHaveLength(1)
  release({ status: 201, body: { order: { ...placed, totalAmount: 2 }, balance: 18 } })
  expect(await screen.findByRole('heading', { name: 'Order placed!' })).toBeInTheDocument()
})

it('shows empty history on a mobile viewport', async () => {
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  page('/app/orders')
  expect(await screen.findByRole('heading', { name: 'No orders yet' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Browse menu' })).toBeInTheDocument()
})

it('shows ready and cancelled orders in recent history, outside the active queue', async () => {
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  reply = (path) => path === minePath ? { body: [
    placed,
    { ...placed, id: 'order-2', queuePosition: 4, status: 'READY' },
    { ...placed, id: 'order-3', queuePosition: 5, status: 'CANCELLED' },
  ] } : { status: 404, body: { error: { message: 'Missing' } } }
  page('/app/orders')
  expect(await screen.findByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  expect(within(screen.getByRole('region', { name: 'Active orders' })).getByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  expect(within(screen.getByRole('region', { name: 'Recent orders' })).getByRole('heading', { name: 'Order #4' })).toBeInTheDocument()
  expect(within(screen.getByRole('region', { name: 'Recent orders' })).getByRole('heading', { name: 'Order #5' })).toBeInTheDocument()
})

it('polls visible order progress and moves ready or cancelled orders into recent history', async () => {
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  const second: MyOrder = { ...placed, id: 'order-2', queuePosition: 4 }
  let orders: MyOrder[] = [placed, second]
  reply = (path) => path === minePath ? { body: orders } : { status: 404, body: { error: { message: 'Missing' } } }
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  page('/app/orders')
  expect(await screen.findByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  expect(within(screen.getByRole('region', { name: 'Active orders' })).getAllByRole('article')).toHaveLength(2)

  orders = [{ ...placed, status: 'IN_PROGRESS' }, second]
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(await screen.findByText('Being prepared')).toBeInTheDocument()
  expect(within(screen.getByRole('heading', { name: 'Order #3' }).closest('article')!).getByText('milk: oat')).toBeInTheDocument()
  expect(within(screen.getByRole('heading', { name: 'Order #3' }).closest('article')!).getByText('Total charged:')).toHaveTextContent('14 credits')

  orders = [{ ...placed, status: 'READY' }, second]
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(within(await screen.findByRole('region', { name: 'Recent orders' })).getByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  expect(screen.getByText('Ready to collect')).toBeInTheDocument()
  expect(within(screen.getByRole('region', { name: 'Active orders' })).getByRole('heading', { name: 'Order #4' })).toBeInTheDocument()

  const reads = requests.filter((request) => request.path === minePath).length
  visibility.mockReturnValue('hidden')
  fireEvent(document, new Event('visibilitychange'))
  orders = [{ ...placed, status: 'READY' }, { ...second, status: 'CANCELLED' }]
  await act(async () => { await vi.advanceTimersByTimeAsync(6000) })
  expect(requests.filter((request) => request.path === minePath)).toHaveLength(reads)
  visibility.mockReturnValue('visible')
  fireEvent(document, new Event('visibilitychange'))
  await waitFor(() => expect(within(screen.getByRole('region', { name: 'Recent orders' })).getByRole('heading', { name: 'Order #4' })).toBeInTheDocument())
  expect(screen.getByText('Cancelled')).toBeInTheDocument()
  expect(within(screen.getByRole('region', { name: 'Active orders' })).getByText('No active orders.')).toBeInTheDocument()
})

it('keeps loaded order details during a failed refresh and recovers on retry', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  let failed = false
  reply = (path) => path === minePath ? failed
    ? { status: 503, body: { error: { message: 'Orders temporarily unavailable' } } }
    : { body: [placed] }
    : { status: 404, body: { error: { message: 'Missing' } } }
  page('/app/orders')
  expect(await screen.findByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  failed = true
  fireEvent(document, new Event('visibilitychange'))
  expect(await screen.findByRole('alert')).toHaveTextContent('Orders temporarily unavailable')
  expect(screen.getByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  failed = false
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
})

it('returns an expired participant to this session’s join page', async () => {
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  reply = (path) => path.startsWith('/api/public/')
    ? { body: { id: sessionID, publicSlug: 'sunday-cafe', name: 'Sunday Cafe', description: '', state: 'OPEN' } }
    : { status: 401, body: { error: { message: 'Invalid participant token' } } }
  const { router } = page('/app/orders')
  expect(await screen.findByRole('button', { name: 'Join this cafe' })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/s/sunday-cafe')
})

it('clears a terminal order from the dashboard cache before its next active fetch finishes', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  let status: MyOrder['status'] = 'PLACED'
  let finishActive!: (value: Reply) => void
  reply = (path) => {
    if (path === contextPath) return { body: context(20, 'OPEN', 1) }
    if (path === `${minePath}?active=true`) return status === 'PLACED'
      ? { body: [placed] }
      : new Promise<Reply>((resolve) => { finishActive = resolve })
    if (path === minePath) return { body: [{ ...placed, status }] }
    return { status: 404, body: { error: { message: 'Missing' } } }
  }
  page('/app/dashboard')
  expect(await screen.findByRole('article', { name: 'Order #3' })).toBeInTheDocument()
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'Orders' }))
  expect(await screen.findByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  status = 'READY'
  fireEvent(document, new Event('visibilitychange'))
  expect(within(await screen.findByRole('region', { name: 'Recent orders' })).getByRole('heading', { name: 'Order #3' })).toBeInTheDocument()
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'You' }))
  expect(await screen.findByRole('heading', { name: 'Alex', level: 1 })).toBeInTheDocument()
  expect(within(screen.getByText('Active orders').closest('div')!).getByText('0')).toBeInTheDocument()
  expect(screen.queryByRole('article', { name: 'Order #3' })).not.toBeInTheDocument()
  if (finishActive) await act(async () => finishActive({ body: [] }))
})

it('shows the server-confirmed charge when the price changed after the estimate', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  writeCart(sessionID, { lines: [{ menuItemID: teaID, name: 'Tea', quantity: 1, customizations: {} }], note: '' })
  reply = (path, method) => path === contextPath ? { body: context() } : path === menuPath ? { body: [tea] } : path === ordersPath && method === 'POST'
    ? { status: 201, body: { order: { ...placed, totalAmount: 3 }, balance: 17 } } : { body: [] }
  page('/app/checkout')
  expect(await screen.findByText('Estimated total')).toBeInTheDocument()
  expect(within(screen.getByText('Estimated total').closest('div')!).getByText('2 credits')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Place order' }))
  expect((await screen.findByText('Charged total')).closest('div')!).toHaveTextContent('3 credits')
  expect(screen.getByText('Your balance').closest('div')!).toHaveTextContent('17 credits')
})

it('keeps choices after an insufficient-balance rejection and allows a corrected order', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  writeCart(sessionID, { lines: [{ menuItemID: latteID, name: 'Latte', quantity: 2, customizations: { milk: 'oat' } }], note: 'warm' })
  let rejected = true
  reply = (path, method) => path === contextPath ? { body: context(20) } : path === menuPath ? { body: [latte] } : path === ordersPath && method === 'POST' && rejected
    ? { status: 422, body: { error: { code: 'INSUFFICIENT_BALANCE', message: 'Insufficient balance for this order' } } }
    : path === ordersPath && method === 'POST' ? { status: 201, body: { order: { ...placed, totalAmount: 6 }, balance: 14 } } : { body: [] }
  page('/app/checkout')
  await user.click(await screen.findByRole('button', { name: 'Place order' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Earn more credits or reduce your cart')
  expect(screen.getByLabelText('Quantity for Latte')).toHaveValue(2)
  expect(screen.getByLabelText('milk for Latte')).toHaveValue('oat')
  expect(screen.getByLabelText('Order note (optional)')).toHaveValue('warm')
  expect(readCart(sessionID).lines).toHaveLength(1)
  rejected = false
  await user.clear(screen.getByLabelText('Quantity for Latte'))
  await user.type(screen.getByLabelText('Quantity for Latte'), '1')
  await user.click(screen.getByRole('button', { name: 'Place order' }))
  expect(await screen.findByRole('heading', { name: 'Order placed!' })).toBeInTheDocument()
  expect(requests.filter((request) => request.path === ordersPath && request.method === 'POST')).toHaveLength(2)
})

it.each([
  ['unavailable', 422, 'RULE_VIOLATION', 'order rule violated: menu item is unavailable', 'An item is no longer available'],
  ['validation', 400, 'INVALID_REQUEST', 'invalid order customization', 'review your item choices'],
  ['closed', 409, 'CONFLICT', 'resource conflict: session is not open', 'This cafe is closed'],
])('explains %s placement errors without discarding the cart', async (_, status, code, message, expected) => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  writeCart(sessionID, { lines: [{ menuItemID: teaID, name: 'Tea', quantity: 1, customizations: {} }], note: '' })
  reply = (path, method) => path === contextPath ? { body: context() } : path === menuPath ? { body: [tea] } : path === ordersPath && method === 'POST'
    ? { status, body: { error: { code, message } } } : { body: [] }
  page('/app/checkout')
  await user.click(await screen.findByRole('button', { name: 'Place order' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(expected)
  expect(readCart(sessionID).lines).toHaveLength(1)
  expect(screen.queryByText('Order placed!')).not.toBeInTheDocument()
})

it('refreshes a stale checkout after the cafe closes and keeps the cart for reopening', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  writeCart(sessionID, { lines: [{ menuItemID: teaID, name: 'Tea', quantity: 1, customizations: {} }], note: 'hot' })
  let state = 'OPEN'
  reply = (path, method) => path === contextPath ? { body: context(20, state) } : path === menuPath ? { body: [tea] }
    : path === ordersPath && method === 'POST' ? (state = 'CLOSED', { status: 409, body: { error: { code: 'CONFLICT', message: 'resource conflict: session is not open' } } })
      : { body: [] }
  page('/app/checkout')
  await user.click(await screen.findByRole('button', { name: 'Place order' }))
  expect(await screen.findByText('This cafe is closed. Your cart is saved for review.')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByRole('button', { name: 'Place order' })).toBeDisabled())
  expect(screen.getByText('This cafe is closed. Ordering is unavailable.')).toBeInTheDocument()
  expect(readCart(sessionID).lines).toHaveLength(1)
  expect(screen.getByLabelText('Order note (optional)')).toHaveValue('hot')
  expect(requests.filter((request) => request.path === ordersPath && request.method === 'POST')).toHaveLength(1)
})

it('blocks checkout for a locally closed cafe or stale item and recovers from an orders network error', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  writeCart(sessionID, { lines: [{ menuItemID: latteID, name: 'Latte', quantity: 1, customizations: { milk: 'oat' } }], note: '' })
  reply = (path) => path === contextPath ? { body: context(20, 'CLOSED') } : path === menuPath ? { body: [tea] } : { body: [] }
  page('/app/checkout')
  expect(await screen.findByText('This item is no longer available.')).toBeInTheDocument()
  expect(screen.getByText('This cafe is closed. Ordering is unavailable.')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Place order' })).toBeDisabled()
  expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0)
  cleanup()
  let failed = true
  reply = (path) => path === minePath && failed ? Promise.reject(new TypeError('Network unavailable')) : { body: [] }
  page('/app/orders')
  expect(await screen.findByRole('heading', { name: 'We couldn’t load your orders' })).toBeInTheDocument()
  expect(screen.getByText('Network unavailable')).toBeInTheDocument()
  failed = false
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('heading', { name: 'No orders yet' })).toBeInTheDocument()
})

it('shows a retry for a context failure before the menu query is enabled', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  let failed = true
  reply = (path) => path === contextPath && failed ? { status: 500, body: { error: { message: 'Cafe unavailable' } } }
    : path === contextPath ? { body: context() } : path === menuPath ? { body: [tea] } : { body: [] }
  page('/app/checkout')
  expect(await screen.findByRole('heading', { name: 'We couldn’t load checkout' })).toBeInTheDocument()
  expect(screen.getByText('Cafe unavailable')).toBeInTheDocument()
  failed = false
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('heading', { name: 'Your cart is empty' })).toBeInTheDocument()
})

it('keeps a per-session cart after a checkout network failure', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  writeCart(sessionID, { lines: [{ menuItemID: teaID, name: 'Tea', quantity: 1, customizations: {} }], note: 'hot' })
  expect(readCart('another-session').lines).toHaveLength(0)
  reply = (path, method) => path === contextPath ? { body: context() } : path === menuPath ? { body: [tea] }
    : path === ordersPath && method === 'POST' ? Promise.reject(new TypeError('Network unavailable')) : { body: [] }
  page('/app/checkout')
  await user.click(await screen.findByRole('button', { name: 'Place order' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Network unavailable')
  expect(readCart(sessionID)).toEqual({ lines: [{ menuItemID: teaID, name: 'Tea', quantity: 1, customizations: {} }], note: 'hot' })
  expect(screen.getByLabelText('Order note (optional)')).toHaveValue('hot')
})

it('consumes the checkout receipt and keeps browsing on Menu without replaying the confirmation', async () => {
  const user = userEvent.setup()
  rememberGuestSession({ sessionID, publicSlug: 'sunday-cafe' })
  writeCart(sessionID, { lines: [{ menuItemID: teaID, name: 'Tea', quantity: 1, customizations: {} }], note: '' })
  reply = (path, method) => path === contextPath ? { body: context(18, 'OPEN', 1) } : path === menuPath ? { body: [tea] } : path === ordersPath && method === 'POST'
    ? { status: 201, body: { order: { ...placed, totalAmount: 2 }, balance: 18 } } : { body: [] }
  const { router } = page('/app/checkout')
  await user.click(await screen.findByRole('button', { name: 'Place order' }))
  const modal = await screen.findByRole('dialog', { name: 'Order placed!' })
  expect(router.state.location.pathname).toBe('/app/menu')
  await waitFor(() => expect(router.state.location.state.orderPlacement).toBeUndefined())
  await user.click(within(modal).getByRole('button', { name: 'Keep browsing' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(screen.getByRole('button', { name: 'View cart, 0 items' })).toBeInTheDocument()
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'Orders' }))
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'Menu' }))
  expect(await screen.findByRole('button', { name: 'View cart, 0 items' })).toBeInTheDocument()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(requests.filter((request) => request.path === ordersPath && request.method === 'POST')).toHaveLength(1)
})
