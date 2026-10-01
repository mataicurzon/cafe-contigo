import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import type { Challenge } from './api'

const sessionID = '11111111-1111-1111-1111-111111111111'
const listPath = `/api/admin/sessions/${sessionID}/challenges`
const active: Challenge = {
  id: '22222222-2222-2222-2222-222222222222', title: 'Meet a guest', description: '',
  rewardAmount: 5, evidenceType: 'NONE', repeatPolicy: 'ONCE_PER_PARTICIPANT',
  sortOrder: 0, isActive: true, createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
}
const inactive: Challenge = { ...active, id: '33333333-3333-3333-3333-333333333333', title: 'Share a story', isActive: false }
let list: Challenge[]
let retainHistory: boolean

function page() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const router = createAppRouter(createMemoryHistory({ initialEntries: [`/admin/sessions/${sessionID}/challenges`] }))
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
}

beforeEach(() => {
  list = [active, inactive]
  retainHistory = false
  vi.stubGlobal('fetch', vi.fn(async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    if (path === listPath && method === 'GET') return Response.json(list)
    const challenge = list.find((entry) => path === `${listPath}/${entry.id}`)
    if (challenge && method === 'PATCH') {
      const updated = { ...challenge, ...JSON.parse(String(init?.body)) }
      list = list.map((entry) => entry.id === challenge.id ? updated : entry)
      return Response.json(updated)
    }
    if (challenge && method === 'DELETE') {
      list = list.filter((entry) => entry.id !== challenge.id)
      return retainHistory ? Response.json({ ...challenge, isActive: false }) : new Response(null, { status: 204 })
    }
    return new Response(null, { status: 404 })
  }))
})

afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('filters active and inactive challenges and returns to all without fetching again', async () => {
  const user = userEvent.setup()
  page()
  await screen.findByRole('heading', { name: active.title })
  expect(screen.getByRole('heading', { name: inactive.title })).toBeInTheDocument()
  const filter = screen.getByRole('combobox', { name: 'Challenge status' })
  expect(filter).toHaveValue('all')
  await user.selectOptions(filter, 'active')
  expect(screen.getByRole('heading', { name: active.title })).toBeInTheDocument()
  expect(screen.queryByRole('heading', { name: inactive.title })).not.toBeInTheDocument()
  expect(screen.getByText('1 of 2 shown')).toBeInTheDocument()
  await user.selectOptions(filter, 'inactive')
  expect(screen.queryByRole('heading', { name: active.title })).not.toBeInTheDocument()
  expect(screen.getByRole('heading', { name: inactive.title })).toBeInTheDocument()
  await user.selectOptions(filter, 'all')
  expect(screen.getByRole('heading', { name: active.title })).toBeInTheDocument()
  expect(screen.getByRole('heading', { name: inactive.title })).toBeInTheDocument()
  expect(screen.getByText('2 total')).toBeInTheDocument()
  expect(fetch).toHaveBeenCalledTimes(1)
})

it('distinguishes no matching challenges from a session with no challenges', async () => {
  const user = userEvent.setup()
  list = [inactive]
  page()
  await screen.findByRole('heading', { name: inactive.title })
  await user.selectOptions(screen.getByRole('combobox', { name: 'Challenge status' }), 'active')
  expect(screen.getByRole('heading', { name: 'No active challenges.' })).toBeInTheDocument()
  expect(screen.queryByText('No challenges yet.')).not.toBeInTheDocument()
  expect(screen.getByText('0 of 1 shown')).toBeInTheDocument()
  await user.selectOptions(screen.getByRole('combobox', { name: 'Challenge status' }), 'inactive')
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  await user.click(screen.getByRole('button', { name: 'Delete' }))
  expect(await screen.findByText('No challenges yet.')).toBeInTheDocument()
})

it('keeps the selected filter while deactivating and reactivating challenges', async () => {
  const user = userEvent.setup()
  list = [active]
  page()
  await screen.findByRole('heading', { name: active.title })
  const filter = screen.getByRole('combobox', { name: 'Challenge status' })
  await user.selectOptions(filter, 'active')
  await user.click(screen.getByRole('button', { name: 'Deactivate' }))
  expect(await screen.findByText('No active challenges.')).toBeInTheDocument()
  expect(filter).toHaveValue('active')
  await user.selectOptions(filter, 'inactive')
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('checkbox', { name: 'Active' }))
  await user.click(screen.getByRole('button', { name: 'Save challenge' }))
  expect(await screen.findByText('No inactive challenges.')).toBeInTheDocument()
  await user.selectOptions(filter, 'active')
  expect(screen.getByRole('heading', { name: active.title })).toBeInTheDocument()
})

it.each([false, true])('removes deleted challenges from every filter (history retained: %s)', async (history) => {
  const user = userEvent.setup()
  retainHistory = history
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  page()
  const card = (await screen.findByRole('heading', { name: active.title })).closest('article')!
  await user.click(within(card).getByRole('button', { name: 'Delete' }))
  await waitFor(() => expect(screen.queryByRole('heading', { name: active.title })).not.toBeInTheDocument())
  expect(screen.getByText(history ? 'Challenge removed from setup; history retained.' : 'Challenge deleted.')).toBeInTheDocument()
  await user.selectOptions(screen.getByRole('combobox', { name: 'Challenge status' }), 'inactive')
  expect(screen.queryByRole('heading', { name: active.title })).not.toBeInTheDocument()
  expect(screen.getByRole('heading', { name: inactive.title })).toBeInTheDocument()
})
