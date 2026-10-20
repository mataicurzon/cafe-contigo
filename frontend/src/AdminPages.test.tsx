import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import type { Challenge, Session } from './api'

const draft: Session = {
  id: '11111111-1111-1111-1111-111111111111', name: 'Sunday Cafe', description: 'Coffee with friends',
  publicSlug: 'sunday-cafe', state: 'DRAFT', startsAt: null, endsAt: null, openedAt: null,
  closedAt: null, createdAt: '2026-09-24T12:00:00Z', updatedAt: '2026-09-24T12:00:00Z',
}

type MockReply = { status?: number; body?: unknown }
let requests: Array<{ path: string; method: string; body: unknown }>
let reply: (path: string, method: string, body: unknown) => MockReply

function page(path: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return { router, queryClient }
}

beforeEach(() => {
  window.localStorage.clear()
  requests = []
  reply = () => ({ status: 404, body: { error: { message: 'Not found' } } })
  vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => {
    const path = input
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) as unknown : null
    requests.push({ path, method, body })
    expect(init?.credentials).toBe('include')
    const result = reply(path, method, body)
    return new Response(result.body === undefined ? null : JSON.stringify(result.body), {
      status: result.status ?? 200,
      headers: result.body === undefined ? undefined : { 'Content-Type': 'application/json' },
    })
  }))
})

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

describe('admin workflow', () => {
  it('returns to the host session list when the host clicks the logo', async () => {
    reply = (path) => ({ body: path === '/api/admin/sessions' ? [draft] : draft })
    const user = userEvent.setup()
    const { router } = page(`/admin/sessions/${draft.id}`)
    expect(await screen.findByRole('heading', { name: 'Sunday Cafe' })).toBeInTheDocument()
    await user.click(screen.getByRole('link', { name: 'Cafe Contigo' }))
    expect(await screen.findByRole('heading', { name: 'Your cafe sessions' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/admin/sessions')
    expect(screen.getByRole('link', { name: /Sunday Cafe/ })).toBeInTheDocument()
  })

  it('shows actionable validation and credential errors on login', async () => {
    const user = userEvent.setup()
    reply = () => ({ status: 401, body: { error: { message: 'Invalid credentials' } } })
    page('/admin/login')
    await user.click(await screen.findByRole('button', { name: 'Sign in' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Enter your cafe slug')
    await user.type(await screen.findByLabelText('Cafe slug'), 'home')
    await user.type(screen.getByLabelText('Shared passcode'), 'wrong')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('doesn’t match')
    expect(requests[0]).toMatchObject({ path: '/api/admin/login', method: 'POST', body: { tenantSlug: 'home', passcode: 'wrong' } })
  })

  it('signs in, creates a draft, edits it, opens and closes it, copies the link, and logs out', async () => {
    const user = userEvent.setup()
    let current = draft
    const clipboard = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: clipboard } })
    reply = (path, method, body) => {
      if (path === '/api/admin/login') return { body: { tenant: { id: 'tenant', slug: 'home', name: 'Home Cafe' } } }
      if (path === '/api/admin/sessions' && method === 'GET') return { body: [] }
      if (path === '/api/admin/sessions' && method === 'POST') {
        current = { ...draft, ...(body as object) }
        return { status: 201, body: current }
      }
      if (path === `/api/admin/sessions/${draft.id}` && method === 'GET') return { body: current }
      if (path === `/api/admin/sessions/${draft.id}` && method === 'PATCH') {
        current = { ...current, ...(body as object) }
        return { body: current }
      }
      if (path.endsWith('/open')) { current = { ...current, state: 'OPEN' }; return { body: current } }
      if (path.endsWith('/close')) { current = { ...current, state: 'CLOSED' }; return { body: current } }
      if (path === '/api/admin/logout') return { status: 204 }
      return { status: 404, body: { error: { message: 'Not found' } } }
    }
    page('/admin/login')
    await user.type(await screen.findByLabelText('Cafe slug'), 'home')
    await user.type(screen.getByLabelText('Shared passcode'), 'coffee')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('heading', { name: 'Your cafe sessions' })).toBeInTheDocument()
    expect(await screen.findByText('Your first cafe starts here.')).toBeInTheDocument()
    await user.type(screen.getByLabelText('Session name *'), 'Sunday Cafe')
    expect(screen.getByRole('textbox', { name: /Public link slug/ })).toHaveValue('sunday-cafe')
    await user.click(screen.getByRole('button', { name: 'Create draft session' }))
    expect(await screen.findByRole('heading', { name: 'Details' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Open session' })).toBeInTheDocument()
    await user.clear(screen.getByLabelText('Description'))
    await user.type(screen.getByLabelText('Description'), 'Espresso for everyone')
    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    expect(await screen.findByText('Details saved.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Open session' }))
    expect(await screen.findByRole('button', { name: 'Close session' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Copy guest link' }))
    await waitFor(() => expect(clipboard).toHaveBeenCalledWith('http://localhost:3000/s/sunday-cafe'))
    await user.click(screen.getByRole('button', { name: 'Close session' }))
    expect(await screen.findByRole('button', { name: 'Reopen session' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Log out' }))
    expect(await screen.findByRole('heading', { name: 'Host sign in' })).toBeInTheDocument()
    expect(requests.map((request) => request.method)).toContain('PATCH')
  })

  it('restores an authenticated route from the cookie and redirects on 401', async () => {
    reply = (path) => path === '/api/admin/sessions' ? { body: [draft] } : { status: 404 }
    const { router } = page('/admin/sessions')
    expect(await screen.findByRole('heading', { name: 'Sunday Cafe' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/admin/sessions')
    cleanup()
    reply = () => ({ status: 401, body: { error: { message: 'Invalid session' } } })
    page('/admin/sessions')
    expect(await screen.findByRole('heading', { name: 'Host sign in' })).toBeInTheDocument()
  })

  it('shows an open public cafe with a name form after a missing participant cookie', async () => {
    reply = (path) => path === '/api/public/sessions/sunday-cafe'
      ? { body: { id: draft.id, publicSlug: draft.publicSlug, name: draft.name, description: draft.description, state: 'OPEN' } }
      : { status: 401, body: { error: { message: 'Invalid participant token' } } }
    page('/s/sunday-cafe')
    const heading = await screen.findByRole('heading', { name: 'Sunday Cafe' })
    expect(await within(heading.closest('section')!).findByRole('button', { name: 'Join this cafe' })).toBeInTheDocument()
    expect(screen.getByLabelText('Your name')).toBeInTheDocument()
    expect(requests[0].path).toBe('/api/public/sessions/sunday-cafe')
  })
})

describe('admin challenges', () => {
  const challenge: Challenge = {
    id: '22222222-2222-2222-2222-222222222222', title: 'Say hello', description: 'Meet another guest',
    rewardAmount: 5, evidenceType: 'NONE', repeatPolicy: 'ONCE_PER_PARTICIPANT', sortOrder: 0,
    isActive: true, createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
  }
  const path = `/api/admin/sessions/${draft.id}/challenges`

  it('confirms deletion and removes an unused challenge', async () => {
    const user = userEvent.setup()
    let list = [challenge]
    reply = (requestPath, method) => {
      if (requestPath === path && method === 'GET') return { body: list }
      if (requestPath === `${path}/${challenge.id}` && method === 'DELETE') { list = []; return { status: 204 } }
      return { status: 404 }
    }
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    page(`/admin/sessions/${draft.id}/challenges`)
    await screen.findByRole('heading', { name: 'Say hello' })
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('completion history'))
    expect(requests.filter((request) => request.method === 'DELETE')).toHaveLength(0)
    confirm.mockReturnValue(true)
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText('Challenge deleted.')).toBeInTheDocument()
    expect(screen.getByText('No challenges yet.')).toBeInTheDocument()
  })

  it('hides a completed challenge after Delete while preserving the inactive record', async () => {
    const user = userEvent.setup()
    let list = [challenge]
    reply = (requestPath, method) => {
      if (requestPath === path && method === 'GET') return { body: list }
      if (requestPath === `${path}/${challenge.id}` && method === 'DELETE') {
        list = []
        return { body: { ...challenge, isActive: false } }
      }
      return { status: 404 }
    }
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    page(`/admin/sessions/${draft.id}/challenges`)
    await screen.findByRole('heading', { name: 'Say hello' })
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText('Challenge removed from setup; history retained.')).toBeInTheDocument()
    expect(requests.filter((request) => request.path === path && request.method === 'GET')).toHaveLength(2)
    expect(screen.queryByRole('heading', { name: 'Say hello' })).not.toBeInTheDocument()
    expect(screen.getByText('No challenges yet.')).toBeInTheDocument()
  })

  it('creates, edits, and deactivates a challenge without deleting history', async () => {
    const user = userEvent.setup()
    let list: Challenge[] = []
    reply = (requestPath, method, body) => {
      if (requestPath === path && method === 'GET') return { body: list }
      if (requestPath === path && method === 'POST') {
        list = [{ ...challenge, ...(body as object) }]
        return { status: 201, body: list[0] }
      }
      if (requestPath === `${path}/${challenge.id}` && method === 'PATCH') {
        list = [{ ...list[0], ...(body as object) }]
        return { body: list[0] }
      }
      return { status: 404 }
    }
    page(`/admin/sessions/${draft.id}/challenges`)
    expect(await screen.findByText('No challenges yet.')).toBeInTheDocument()
    await user.type(screen.getByLabelText('Title *'), 'Say hello')
    await user.clear(screen.getByLabelText('Reward points *'))
    await user.type(screen.getByLabelText('Reward points *'), '5')
    await user.click(screen.getByRole('button', { name: 'Create challenge' }))
    expect(await screen.findByRole('heading', { name: 'Say hello' })).toBeInTheDocument()
    expect(screen.getByText('5 points')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByRole('heading', { name: 'Edit challenge' })).toBeInTheDocument()
    await user.clear(screen.getByLabelText('Reward points *'))
    await user.type(screen.getByLabelText('Reward points *'), '8')
    await user.selectOptions(screen.getByLabelText('Response required'), 'TEXT')
    await user.click(screen.getByRole('button', { name: 'Save challenge' }))
    expect(await screen.findByText('8 points')).toBeInTheDocument()
    expect(within(screen.getByRole('article')).getByText('Text response')).toBeInTheDocument()
    expect(requests.filter((request) => request.method === 'PATCH')[0].body).toEqual({
      title: 'Say hello', description: '', rewardAmount: 8, evidenceType: 'TEXT',
      repeatPolicy: 'ONCE_PER_PARTICIPANT', sortOrder: 0, isActive: true,
    })
    await user.click(screen.getByRole('button', { name: 'Deactivate' }))
    expect(await within(screen.getByRole('article')).findByText('Inactive')).toBeInTheDocument()
    expect(requests.filter((request) => request.method === 'DELETE')).toHaveLength(0)
    expect(requests.filter((request) => request.method === 'PATCH').at(-1)?.body).toEqual({ isActive: false })
  })

  it('creates photo challenges and lets the host switch to text and photo', async () => {
    const user = userEvent.setup()
    let current: Challenge | null = null
    reply = (requestPath, method, body) => {
      if (requestPath === path && method === 'GET') return { body: current ? [current] : [] }
      if (requestPath === path && method === 'POST') {
        current = { ...challenge, ...(body as object) }
        return { status: 201, body: current }
      }
      if (requestPath === `${path}/${challenge.id}` && method === 'PATCH') {
        current = { ...current!, ...(body as object) }
        return { body: current }
      }
      return { status: 404 }
    }
    page(`/admin/sessions/${draft.id}/challenges`)
    await screen.findByText('No challenges yet.')
    await user.type(screen.getByLabelText('Title *'), 'Photo challenge')
    await user.selectOptions(screen.getByLabelText('Response required'), 'PHOTO')
    await user.click(screen.getByRole('button', { name: 'Create challenge' }))
    expect(await screen.findByRole('heading', { name: 'Photo challenge' })).toBeInTheDocument()
    expect(within(screen.getByRole('article')).getByText('Photo')).toBeInTheDocument()
    expect(requests.find((request) => request.method === 'POST')?.body).toMatchObject({ evidenceType: 'PHOTO' })
    await user.click(screen.getByRole('button', { name: 'Edit' }))
    await user.selectOptions(screen.getByLabelText('Response required'), 'TEXT_AND_PHOTO')
    await user.click(screen.getByRole('button', { name: 'Save challenge' }))
    expect(await within(screen.getByRole('article')).findByText('Text and photo')).toBeInTheDocument()
    expect(requests.find((request) => request.method === 'PATCH')?.body).toMatchObject({ evidenceType: 'TEXT_AND_PHOTO' })
  })

  it('validates fields and shows API errors', async () => {
    const user = userEvent.setup()
    reply = (requestPath, method) => requestPath === path && method === 'GET' ? { body: [] }
      : { status: 422, body: { error: { message: 'Challenge could not be saved' } } }
    page(`/admin/sessions/${draft.id}/challenges`)
    await screen.findByText('No challenges yet.')
    await user.click(screen.getByRole('button', { name: 'Create challenge' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Add a challenge title')
    expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0)
    await user.type(screen.getByLabelText('Title *'), 'Say hello')
    await user.clear(screen.getByLabelText('Reward points *'))
    await user.type(screen.getByLabelText('Reward points *'), '-1')
    await user.click(screen.getByRole('button', { name: 'Create challenge' }))
    expect(screen.getByRole('alert')).toHaveTextContent('non-negative whole number')
    expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0)
    await user.clear(screen.getByLabelText('Reward points *'))
    await user.type(screen.getByLabelText('Reward points *'), '5')
    await user.click(screen.getByRole('button', { name: 'Create challenge' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Challenge could not be saved')
  })
})

describe('admin participants', () => {
  const path = `/api/admin/sessions/${draft.id}/participants`
  const sessionPath = `/api/admin/sessions/${draft.id}`
  const openSession = { ...draft, state: 'OPEN' }
  const guest = {
    id: '33333333-3333-3333-3333-333333333333', displayName: 'Alex Doe', balance: 0,
    challengeCompletionCount: 0, orderCount: 0, isActive: true,
    joinedAt: '2026-09-25T00:00:00Z', lastSeenAt: '2026-09-25T01:00:00Z',
  }

  it('shows zero activity, refreshes rewards, and reloads the latest summary', async () => {
    const user = userEvent.setup()
    let current = guest
    reply = (requestPath) => requestPath === path ? { body: [current] } : requestPath === sessionPath ? { body: openSession } : { status: 404 }
    page(`/admin/sessions/${draft.id}/participants`)
    const card = await screen.findByRole('heading', { name: 'Alex Doe' })
    await user.click(screen.getByRole('button', { name: 'Show details for Alex Doe' }))
    expect(within(card.closest('article')!).getByText('Balance').nextElementSibling).toHaveTextContent('0')
    expect(within(card.closest('article')!).getByText('Challenges completed').nextElementSibling).toHaveTextContent('0')
    current = { ...guest, balance: 5, challengeCompletionCount: 1 }
    await user.click(screen.getByRole('button', { name: 'Refresh' }))
    await waitFor(() => expect(within(screen.getByText('Balance').closest('div')!).getByText('5')).toBeInTheDocument())
    expect(within(screen.getByText('Challenges completed').closest('div')!).getByText('1')).toBeInTheDocument()
    cleanup()
    page(`/admin/sessions/${draft.id}/participants`)
    await user.click(await screen.findByRole('button', { name: 'Show details for Alex Doe' }))
    const balanceLabel = await screen.findByText('Balance')
    expect(within(balanceLabel.closest('div')!).getByText('5')).toBeInTheDocument()
    expect(requests.filter((request) => request.path === path)).toHaveLength(3)
  })

  it('shows empty, service error, and expired admin states', async () => {
    reply = (requestPath) => requestPath === path ? { body: [] } : requestPath === sessionPath ? { body: openSession } : { status: 404 }
    page(`/admin/sessions/${draft.id}/participants`)
    expect(await screen.findByRole('heading', { name: 'No participants yet' })).toBeInTheDocument()
    cleanup()
    reply = (requestPath) => requestPath === sessionPath ? { body: openSession } : { status: 500, body: { error: { message: 'Service unavailable' } } }
    page(`/admin/sessions/${draft.id}/participants`)
    expect(await screen.findByText('Service unavailable')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '← Session details' })).toBeInTheDocument()
    cleanup()
    reply = (requestPath) => requestPath === sessionPath ? { body: openSession } : { status: 401, body: { error: { message: 'Invalid session' } } }
    page(`/admin/sessions/${draft.id}/participants`)
    expect(await screen.findByRole('heading', { name: 'Host sign in' })).toBeInTheDocument()
  })
})

describe('guest join', () => {
  const open = { id: draft.id, publicSlug: draft.publicSlug, name: draft.name, description: draft.description, state: 'OPEN' }
  const joined = { session: { id: draft.id, name: draft.name, state: 'OPEN' }, participant: { id: 'participant-1', displayName: 'Alex Doe', joinedAt: '2026-09-25T00:00:00Z' } }

  it('joins and reaches the dashboard with session metadata saved', async () => {
    const user = userEvent.setup()
    let authenticated = false
    reply = (path, method) => {
      if (path === '/api/public/sessions/sunday-cafe') return { body: open }
      if (path.endsWith('/me')) return authenticated
        ? { body: { session: joined.session, participant: joined.participant, balance: 0, activeOrderCount: 0 } }
        : { status: 401, body: { error: { message: 'Invalid participant token' } } }
      if (method === 'POST') { authenticated = true; return { status: 201, body: joined } }
      return { status: 404 }
    }
    const { router } = page('/s/sunday-cafe')
    await user.type(await screen.findByLabelText('Your name'), ' Alex   Doe ')
    await user.click(screen.getByRole('button', { name: 'Join this cafe' }))
    expect(await screen.findByRole('heading', { name: 'Alex Doe', level: 1 })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/app/dashboard')
    expect(requests.find((request) => request.method === 'POST')).toMatchObject({
      path: '/api/public/sessions/sunday-cafe/participants', body: { displayName: 'Alex Doe' },
    })
    expect(JSON.parse(window.localStorage.getItem('cafe_contigo_guest_session')!)).toEqual({ sessionID: draft.id, publicSlug: draft.publicSlug })
  })

  it.each(['OPEN', 'CLOSED'] as const)('asks before resuming an existing participant in an %s session', async (state) => {
    const user = userEvent.setup()
    reply = (path) => path === '/api/public/sessions/sunday-cafe' ? { body: { ...open, state } }
      : path.endsWith('/me') ? { body: { session: { ...joined.session, state }, participant: joined.participant, balance: 0, activeOrderCount: 0 } }
      : { body: [] }
    const { router } = page('/s/sunday-cafe')
    const resume = await screen.findByRole('button', { name: 'Continue as Alex Doe' })
    expect(router.state.location.pathname).toBe('/s/sunday-cafe')
    if (state === 'CLOSED') expect(screen.queryByRole('button', { name: 'Join as someone else' })).not.toBeInTheDocument()
    await user.click(resume)
    await waitFor(() => expect(router.state.location.pathname).toBe('/app/dashboard'))
    expect(requests.map((request) => request.method)).not.toContain('POST')
  })

  it('lets a returning browser join as someone else and clears the previous cart', async () => {
    const user = userEvent.setup()
    let current = joined.participant
    window.sessionStorage.setItem(`cafe_contigo_cart:${draft.id}`, JSON.stringify({ lines: [], note: 'Previous guest note' }))
    reply = (path, method, body) => {
      if (path === '/api/public/sessions/sunday-cafe') return { body: open }
      if (method === 'POST') {
        current = { ...joined.participant, id: 'participant-2', displayName: (body as { displayName: string }).displayName }
        return { status: 201, body: { ...joined, participant: current } }
      }
      if (path.endsWith('/me')) return { body: { session: joined.session, participant: current, balance: 0, activeOrderCount: 0 } }
      return { status: 404 }
    }
    const { router } = page('/s/sunday-cafe')
    await user.click(await screen.findByRole('button', { name: 'Join as someone else' }))
    await user.type(screen.getByLabelText('Your name'), 'Sam Lee')
    await user.click(screen.getByRole('button', { name: 'Join this cafe' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/app/dashboard'))
    expect(await screen.findByText('Sam Lee')).toBeInTheDocument()
    expect(JSON.parse(window.sessionStorage.getItem(`cafe_contigo_cart:${draft.id}`)!)).toEqual({ lines: [], note: '' })
  })

  it('rejects a taken name after token loss and does not expire admin auth', async () => {
    const user = userEvent.setup()
    const expired = vi.fn()
    window.addEventListener('admin-auth-expired', expired)
    reply = (path, method) => {
      if (path === '/api/public/sessions/sunday-cafe') return { body: open }
      if (path.endsWith('/me')) return { status: 401, body: { error: { message: 'Invalid participant token' } } }
      if (method === 'POST') return { status: 409, body: { error: { code: 'PARTICIPANT_NAME_TAKEN', message: 'This name is already taken. Please choose another name.' } } }
      return { status: 404 }
    }
    page('/s/sunday-cafe')
    await user.type(await screen.findByLabelText('Your name'), 'alex   doe')
    await user.click(screen.getByRole('button', { name: 'Join this cafe' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('This name is already taken')
    expect(requests.find((request) => request.method === 'POST')?.body).toEqual({ displayName: 'alex doe' })
    expect(expired).not.toHaveBeenCalled()
    window.removeEventListener('admin-auth-expired', expired)
  })

  it('validates the name and shows a join API failure', async () => {
    const user = userEvent.setup()
    reply = (path, method) => path === '/api/public/sessions/sunday-cafe' ? { body: open }
      : method === 'POST' ? { status: 500, body: { error: { message: 'Please try again later' } } }
      : { status: 401 }
    page('/s/sunday-cafe')
    const button = await screen.findByRole('button', { name: 'Join this cafe' })
    await user.click(button)
    expect(screen.getByRole('alert')).toHaveTextContent('Enter a display name')
    expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0)
    await user.type(screen.getByLabelText('Your name'), 'Alex')
    await user.click(button)
    expect(await screen.findByRole('alert')).toHaveTextContent('Please try again later')
  })

  it.each(['DRAFT', 'CLOSED'] as const)('keeps %s sessions unavailable for new joins', async (state) => {
    reply = (path) => path === '/api/public/sessions/sunday-cafe'
      ? { body: { ...open, state } }
      : { status: 401, body: { error: { message: 'Invalid participant token' } } }
    page('/s/sunday-cafe')
    expect(await screen.findByRole('heading', { name: 'Sunday Cafe' })).toBeInTheDocument()
    if (state === 'CLOSED') await screen.findByText('This cafe has finished for now.')
    expect(screen.queryByRole('button', { name: 'Join this cafe' })).not.toBeInTheDocument()
    expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0)
  })

  it('shows a useful lookup failure for an unknown slug', async () => {
    reply = () => ({ status: 404, body: { error: { message: 'Session not found' } } })
    page('/s/unknown')
    expect(await screen.findByText('Check the link with your host and try again.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Join this cafe' })).not.toBeInTheDocument()
  })
})
