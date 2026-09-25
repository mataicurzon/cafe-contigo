import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import type { Session } from './api'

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

  it('shows a public landing page from the slug without admin credentials', async () => {
    reply = (path) => path === '/api/public/sessions/sunday-cafe'
      ? { body: { id: draft.id, publicSlug: draft.publicSlug, name: draft.name, description: draft.description, state: 'OPEN' } }
      : { status: 404 }
    page('/s/sunday-cafe')
    const heading = await screen.findByRole('heading', { name: 'Sunday Cafe' })
    expect(within(heading.closest('section')!).getByText('The cafe is open. Guest sign-in is coming soon.')).toBeInTheDocument()
    expect(requests[0].path).toBe('/api/public/sessions/sunday-cafe')
  })
})
