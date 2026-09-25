import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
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

function page(path = '/app/dashboard') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router, queryClient }
}

beforeEach(() => {
  window.localStorage.clear()
  calls = []
  reply = () => ({ body: context })
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    calls.push(path)
    expect(init?.credentials).toBe('include')
    const result = reply(path)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('shows the session, participant, empty balance, active orders, and usable future destinations on a narrow viewport', async () => {
  window.innerWidth = 375
  rememberGuestSession(reference)
  reply = (path) => ({ body: path.endsWith('/challenges') ? [] : context })
  const user = userEvent.setup()
  const { router } = page()
  expect(await screen.findByRole('heading', { name: 'Sunday Cafe' })).toBeInTheDocument()
  expect(screen.getByText('Alex Doe')).toBeInTheDocument()
  expect(screen.getByText('open')).toBeInTheDocument()
  expect(within(screen.getByText('Your balance').closest('div')!).getByText('0')).toBeInTheDocument()
  expect(within(screen.getByText('Active orders').closest('div')!).getByText('0')).toBeInTheDocument()
  const navigation = screen.getByRole('navigation', { name: 'Guest navigation' })
  expect(within(navigation).getByRole('link', { name: 'Menu' })).toBeInTheDocument()
  expect(within(navigation).getByRole('link', { name: 'Metrics' })).toBeInTheDocument()
  await user.click(within(navigation).getByRole('link', { name: 'Challenges' }))
  expect(await screen.findByRole('heading', { name: 'No challenges yet' })).toBeInTheDocument()
  await user.click(screen.getByRole('link', { name: 'Your balance: 0' }))
  expect(await screen.findByRole('heading', { name: 'Sunday Cafe' })).toBeInTheDocument()
  expect(router.state.location.pathname).toBe('/app/dashboard')
})

it('restores the same participant after the dashboard is reopened', async () => {
  rememberGuestSession(reference)
  page()
  expect(await screen.findByText('Alex Doe')).toBeInTheDocument()
  cleanup()
  page()
  expect(await screen.findByText('Alex Doe')).toBeInTheDocument()
  expect(calls).toEqual([`/api/sessions/${sessionID}/me`, `/api/sessions/${sessionID}/me`])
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

it('explains how to recover when this browser has no saved cafe', async () => {
  page()
  expect(await screen.findByRole('heading', { name: 'Open your invitation link' })).toBeInTheDocument()
  expect(calls).toHaveLength(0)
})

it('shows an API failure with a retry action', async () => {
  rememberGuestSession(reference)
  reply = () => ({ status: 500, body: { error: { message: 'Service unavailable' } } })
  page()
  expect(await screen.findByRole('heading', { name: 'We couldn’t load your dashboard' })).toBeInTheDocument()
  expect(screen.getByText('Service unavailable')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
})

it('refreshes a changed balance within the visible-page polling interval', async () => {
  rememberGuestSession(reference)
  let reads = 0
  reply = () => ({ body: { ...context, balance: ++reads === 1 ? 0 : 9 } })
  page()
  expect(await screen.findByText('Your balance')).toBeInTheDocument()
  expect(within(screen.getByText('Your balance').closest('div')!).getByText('0')).toBeInTheDocument()
  await waitFor(() => expect(within(screen.getByText('Your balance').closest('div')!).getByText('9')).toBeInTheDocument(), { timeout: 6500 })
  expect(reads).toBeGreaterThanOrEqual(2)
}, 8000)
