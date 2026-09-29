import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import { rememberGuestSession } from './guestSession'
import type { ParticipantChallenge } from './api'

const sessionID = '11111111-1111-1111-1111-111111111111'
const challengeID = '22222222-2222-2222-2222-222222222222'
const reference = { sessionID, publicSlug: 'sunday-cafe' }
const challenge: ParticipantChallenge = {
  id: challengeID, title: 'Say hello', description: 'Meet someone new', rewardAmount: 5,
  evidenceType: 'NONE', repeatPolicy: 'ONCE_PER_PARTICIPANT', completed: false,
}
const listPath = `/api/sessions/${sessionID}/challenges`
const contextPath = `/api/sessions/${sessionID}/me`
const completionPath = `${listPath}/${challengeID}/completions`
const historyPath = `${listPath}/completions/mine`
type Reply = { status?: number; body: unknown }
let requests: Array<{ path: string; method: string; body: unknown }>
let reply: (path: string, method: string, body: unknown) => Reply

function page(path = '/app/challenges') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router, queryClient }
}

beforeEach(() => {
  window.localStorage.clear()
  requests = []
  reply = (path) => path === listPath ? { body: [challenge] } : { body: {
    session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' },
    participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0,
  } }
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) as unknown : null
    requests.push({ path, method, body })
    expect(init?.credentials).toBe('include')
    const result = reply(path, method, body)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { 'Content-Type': 'application/json' } })
  }))
})

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('completes a one-shot challenge once, refreshes the balance, and restores status on reentry', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let completed = false
  let balance = 0
  reply = (path, method) => {
    if (path === listPath) return { body: [{ ...challenge, completed }] }
    if (path === contextPath) return { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance, activeOrderCount: 0 } }
    if (path === completionPath && method === 'POST') {
      completed = true; balance = 5
      return { status: 201, body: { completion: { id: 'completion-1', completedAt: '2026-09-25T00:00:00Z' }, ledgerEntry: { id: 'ledger-1', amount: 5 }, balance } }
    }
    return { status: 404, body: { error: { message: 'Not found' } } }
  }
  page()
  const link = await screen.findByRole('link', { name: /Say hello/ })
  expect(link).toHaveTextContent('5 points')
  await user.click(link)
  expect(await screen.findByRole('heading', { name: 'Say hello' })).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Complete challenge' }))
  expect(await screen.findByText(/You earned 5 points. Your balance is 5/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
  expect(requests.filter((request) => request.method === 'POST')).toEqual([{ path: completionPath, method: 'POST', body: { response: {} } }])
  await user.click(within(screen.getByRole('navigation', { name: 'Guest navigation' })).getByRole('link', { name: 'Dashboard' }))
  await waitFor(() => expect(within(screen.getByText('Your balance').closest('div')!).getByText('5')).toBeInTheDocument())
  cleanup()
  page(`/app/challenges/${challengeID}`)
  expect(await screen.findByText(/You’ve completed this challenge/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
})

it('validates text and displays a duplicate completion error', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let completed = false
  reply = (path, method) => {
    if (path === listPath) return { body: [{ ...challenge, evidenceType: 'TEXT', completed }] }
    if (path === completionPath && method === 'POST') {
      completed = true
      return { status: 422, body: { error: { message: 'one-shot challenge already completed' } } }
    }
    return { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 5, activeOrderCount: 0 } }
  }
  page(`/app/challenges/${challengeID}`)
  const button = await screen.findByRole('button', { name: 'Complete challenge' })
  await user.click(button)
  expect(screen.getByRole('alert')).toHaveTextContent('Add a response')
  expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0)
  await user.type(screen.getByLabelText('Your response'), '  Nice to meet you  ')
  await user.click(button)
  expect(requests.filter((request) => request.method === 'POST')[0].body).toEqual({ response: { text: 'Nice to meet you' } })
  expect(await screen.findByText(/You’ve completed this challenge/)).toBeInTheDocument()
  expect(screen.getByRole('alert')).toHaveTextContent('one-shot challenge already completed')
  expect(requests.filter((request) => request.method === 'POST')).toHaveLength(1)
})

it('shows empty, closed, missing, and API failure states', async () => {
  rememberGuestSession(reference)
  reply = (path) => path === listPath ? { body: [] } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 } }
  page()
  expect(await screen.findByRole('heading', { name: 'No challenges yet' })).toBeInTheDocument()
  expect(screen.getByText(/can’t complete them now/)).toBeInTheDocument()
  cleanup()
  reply = (path) => path === listPath ? { body: [challenge] } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 } }
  page(`/app/challenges/${challengeID}`)
  expect(await screen.findByText(/Challenges are read-only/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
  cleanup()
  page('/app/challenges/missing')
  expect(await screen.findByRole('heading', { name: 'Challenge unavailable' })).toBeInTheDocument()
  cleanup()
  reply = (path) => path === listPath ? { status: 500, body: { error: { message: 'Try later' } } } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 } }
  page()
  expect(await screen.findByRole('heading', { name: 'We couldn’t load challenges' })).toBeInTheDocument()
  expect(screen.getByText('Try later')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
})

it('shows past completions after a completed challenge is removed from the active list', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  reply = (path) => path === listPath ? { body: [] } : path === historyPath ? { body: [{
    id: 'completion-1', challengeID, challengeTitle: 'Say hello', completedAt: '2026-09-25T00:00:00Z', earnedAmount: 5,
  }] } : { body: { session: { id: sessionID, name: 'Sunday Cafe', state: 'CLOSED' }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 5, activeOrderCount: 0 } }
  page()
  await screen.findByRole('heading', { name: 'No challenges yet' })
  expect(requests.some((request) => request.path === historyPath)).toBe(false)
  await user.click(screen.getByRole('button', { name: 'View past completions' }))
  expect(await screen.findByText('Say hello')).toBeInTheDocument()
  expect(screen.getByText('5 points earned')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
})

it('turns a stale challenge page read-only when completion discovers the session closed', async () => {
  const user = userEvent.setup()
  rememberGuestSession(reference)
  let state = 'OPEN'
  reply = (path, method) => {
    if (path === listPath) return { body: [challenge] }
    if (path === contextPath) return { body: { session: { id: sessionID, name: 'Sunday Cafe', state }, participant: { id: 'participant-1', displayName: 'Alex' }, balance: 0, activeOrderCount: 0 } }
    if (path === completionPath && method === 'POST') {
      state = 'CLOSED'
      return { status: 409, body: { error: { code: 'CONFLICT', message: 'session is not open' } } }
    }
    return { status: 404, body: { error: { message: 'Not found' } } }
  }
  page(`/app/challenges/${challengeID}`)
  await user.click(await screen.findByRole('button', { name: 'Complete challenge' }))
  expect(await screen.findByText('This cafe is closed. Challenges are read-only.')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Complete challenge' })).not.toBeInTheDocument()
  expect(requests.filter((request) => request.path === completionPath)).toHaveLength(1)
  expect(requests.filter((request) => request.path === contextPath)).toHaveLength(2)
})

it('sends an expired participant back to the join page and handles missing local session', async () => {
  page()
  expect(await screen.findByRole('heading', { name: 'Open your invitation link' })).toBeInTheDocument()
  expect(requests).toHaveLength(0)
  cleanup()
  rememberGuestSession(reference)
  reply = (path) => path.startsWith('/api/public/')
    ? { body: { id: sessionID, name: 'Sunday Cafe', publicSlug: 'sunday-cafe', state: 'OPEN', description: '' } }
    : { status: 401, body: { error: { message: 'Invalid participant token' } } }
  const { router } = page()
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/sunday-cafe'))
  expect(await screen.findByRole('button', { name: 'Join this cafe' })).toBeInTheDocument()
})
