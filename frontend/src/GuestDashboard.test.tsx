import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import { rememberGuestSession } from './guestSession'

const sessionID = '11111111-1111-1111-1111-111111111111'
const reference = { sessionID, publicSlug: 'sunday-cafe' }
const context = {
  session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' },
  participant: { id: 'participant-1', displayName: 'Alex Doe' },
  balance: 0, activeOrderCount: 0,
}
let calls: string[]
let reply: (path: string) => { status?: number; body: unknown }
const activePath = `/api/sessions/${sessionID}/orders/mine?active=true`
const order = {
  id: 'order-1', status: 'PLACED', totalAmount: 6, queuePosition: 3, placedAt: '2026-09-25T12:00:00Z',
  items: [{ menuItemName: 'Latte', unitPriceAmount: 6, quantity: 1, customizations: {} }],
}

function page(path = '/app/dashboard') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router, queryClient }
}

beforeEach(() => {
  window.localStorage.clear()
  calls = []
  reply = (path) => ({ body: path === activePath ? [] : context })
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    calls.push(path)
    expect(init?.credentials).toBe('include')
    const result = reply(path)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('returns to the current cafe dashboard when the guest clicks the logo', async () => {
  rememberGuestSession(reference)
  reply = (path) => ({ body: path === activePath || path.endsWith('/challenges') ? [] : context })
  const user = userEvent.setup()
  const { router } = page('/app/challenges')
  expect(await screen.findByRole('heading', { name: 'No challenges yet' })).toBeInTheDocument()
  await user.click(screen.getByRole('link', { name: 'Cafe Contigo' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/app/dashboard'))
  expect(await screen.findByRole('heading', { name: 'Alex Doe', level: 1 })).toBeInTheDocument()
  expect(screen.getByText('Sunday Cafe · Get yappin.')).toBeInTheDocument()
})

it('shows the session, participant, empty balance, active orders, and usable future destinations on a narrow viewport', async () => {
  window.innerWidth = 375
  rememberGuestSession(reference)
  reply = (path) => ({ body: path === activePath || path.endsWith('/challenges') ? [] : context })
  const user = userEvent.setup()
  const { router } = page()
  expect(await screen.findByRole('heading', { name: 'Alex Doe', level: 1 })).toBeInTheDocument()
  expect(screen.getByText('Alex Doe')).toBeInTheDocument()
  expect(screen.getByText('open')).toBeInTheDocument()
  expect(within(screen.getByText('Your balance').closest('div')!).getByText('0')).toBeInTheDocument()
  expect(within(screen.getByText('Active orders').closest('div')!).getByText('0')).toBeInTheDocument()
  const navigation = screen.getByRole('navigation', { name: 'Guest navigation' })
  expect(within(navigation).getAllByRole('link').map((link) => link.textContent)).toEqual(['Challenges', 'Menu', 'You', 'Orders', 'Metrics'])
  expect(within(navigation).getByRole('link', { name: 'You' })).toHaveAttribute('aria-current', 'page')
  expect(screen.queryByText('Explore your cafe')).not.toBeInTheDocument()
  expect(screen.queryByText('Your cafe')).not.toBeInTheDocument()
  expect(screen.getByText('open').closest('header')).toBeInTheDocument()
  expect(within(navigation).getByRole('link', { name: 'Metrics' })).toBeInTheDocument()
  await user.click(within(navigation).getByRole('link', { name: 'Challenges' }))
  expect(await screen.findByRole('heading', { name: 'No challenges yet' })).toBeInTheDocument()
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'You' }))
  expect(await screen.findByRole('heading', { name: 'Alex Doe', level: 1 })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/app/dashboard')
})

it('restores the same participant after the dashboard is reopened', async () => {
  rememberGuestSession(reference)
  page()
  expect(await screen.findByText('Alex Doe')).toBeInTheDocument()
  cleanup()
  page()
  expect(await screen.findByText('Alex Doe')).toBeInTheDocument()
  expect(calls.filter((path) => path.endsWith('/me'))).toEqual([`/api/sessions/${sessionID}/me`, `/api/sessions/${sessionID}/me`])
})

it('returns an expired participant to the relevant guest join page', async () => {
  rememberGuestSession(reference)
  reply = (path) => path.startsWith('/api/public/')
    ? { body: { ...context.session, publicSlug: reference.publicSlug, description: 'Coffee with friends' } }
    : { status: 401, body: { error: { message: 'Invalid participant token' } } }
  const { router } = page()
  expect(await screen.findByRole('button', { name: 'Join this cafe' })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/s/sunday-cafe')
})

it.each(['context', 'orders'] as const)('leaves a usable join page after deactivation is detected by %s', async (firstFailure) => {
  rememberGuestSession(reference)
  let active = true
  reply = (path) => path.startsWith('/api/public/')
    ? { body: { ...context.session, publicSlug: reference.publicSlug, description: '' } }
    : !active ? { status: 401, body: { error: { message: 'Invalid participant token' } } }
      : { body: path === activePath ? [] : context }
  const { router, queryClient } = page()
  expect(await screen.findByText('Alex Doe')).toBeInTheDocument()
  const originalNavigate = router.navigate.bind(router)
  const targets: string[] = []
  vi.spyOn(router, 'navigate').mockImplementation((options) => {
    targets.push(String(options.to))
    if (targets.length > 4) return Promise.resolve()
    return originalNavigate(options)
  })
  active = false
  await queryClient.invalidateQueries({ queryKey: firstFailure === 'context'
    ? ['participant', 'context', sessionID] : ['participant', 'orders', sessionID, 'active'] })
  await waitFor(() => expect(screen.getByRole('button', { name: 'Join this cafe' })).toBeInTheDocument(), { timeout: 1500 })
  expect(router.state.location.pathname).toBe('/s/sunday-cafe')
  expect(targets).toEqual(['/s/$publicSlug'])
})

it('explains how to recover when this browser has no saved cafe', async () => {
  const user = userEvent.setup()
  const { router } = page()
  expect(await screen.findByRole('heading', { name: 'Open your invitation link' })).toBeInTheDocument()
  expect(calls).toHaveLength(0)
  await user.click(screen.getByRole('link', { name: 'Cafe Contigo' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/'))
})

it('shows an API failure with a retry action', async () => {
  rememberGuestSession(reference)
  reply = () => ({ status: 500, body: { error: { message: 'Service unavailable' } } })
  page()
  expect(await screen.findByRole('heading', { name: 'We couldn’t load your dashboard' })).toBeInTheDocument()
  expect(screen.getByText('Service unavailable')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
})

it('shows an active-order refresh error even when the context count is zero', async () => {
  rememberGuestSession(reference)
  reply = (path) => path === activePath
    ? { status: 503, body: { error: { message: 'Orders unavailable' } } }
    : { body: context }
  page()
  expect(await screen.findByText(/Orders unavailable/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
})

it('refreshes a changed balance within the visible-page polling interval', async () => {
  rememberGuestSession(reference)
  let reads = 0
  reply = (path) => ({ body: path === activePath ? [] : { ...context, balance: ++reads === 1 ? 0 : 9 } })
  page()
  expect(await screen.findByText('Your balance')).toBeInTheDocument()
  expect(within(screen.getByText('Your balance').closest('div')!).getByText('0')).toBeInTheDocument()
  await waitFor(() => expect(within(screen.getByText('Your balance').closest('div')!).getByText('9')).toBeInTheDocument(), { timeout: 6500 })
  expect(reads).toBeGreaterThanOrEqual(2)
}, 8000)

it('keeps active order cards and count current through preparation and completion', async () => {
  rememberGuestSession(reference)
  let orders = [order]
  reply = (path) => ({ body: path === activePath ? orders : { ...context, activeOrderCount: 1 } })
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  page()
  expect(await screen.findByRole('article', { name: 'Order #3' })).toBeInTheDocument()
  expect(within(screen.getByText('Active orders').closest('div')!).getByText('1')).toBeInTheDocument()
  orders = [{ ...order, status: 'IN_PROGRESS' }]
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(await screen.findByText(/in progress · 6 credits/)).toBeInTheDocument()

  const reads = calls.filter((path) => path === activePath).length
  visibility.mockReturnValue('hidden')
  fireEvent(document, new Event('visibilitychange'))
  orders = []
  await act(async () => { await vi.advanceTimersByTimeAsync(6000) })
  expect(calls.filter((path) => path === activePath)).toHaveLength(reads)
  expect(screen.getByRole('article', { name: 'Order #3' })).toBeInTheDocument()

  visibility.mockReturnValue('visible')
  fireEvent(document, new Event('visibilitychange'))
  await waitFor(() => expect(within(screen.getByText('Active orders').closest('div')!).getByText('0')).toBeInTheDocument())
  expect(screen.queryByRole('article', { name: 'Order #3' })).not.toBeInTheDocument()
  expect(screen.queryByRole('region', { name: 'Your active orders' })).not.toBeInTheDocument()
})

it('shows a new order even before the slower dashboard context count changes', async () => {
  rememberGuestSession(reference)
  let orders: typeof order[] = []
  reply = (path) => ({ body: path === activePath ? orders : context })
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  page()
  expect(await screen.findByRole('heading', { name: 'Alex Doe', level: 1 })).toBeInTheDocument()
  expect(within(screen.getByText('Active orders').closest('div')!).getByText('0')).toBeInTheDocument()
  orders = [order]
  await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
  expect(await screen.findByRole('article', { name: 'Order #3' })).toBeInTheDocument()
  expect(within(screen.getByText('Active orders').closest('div')!).getByText('1')).toBeInTheDocument()
})
