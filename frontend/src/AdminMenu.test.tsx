import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createAppRouter } from './routeTree'
import type { MenuItem, Session } from './api'

const sessionID = '11111111-1111-1111-1111-111111111111'
const menuPath = `/api/admin/sessions/${sessionID}/menu`
const item: MenuItem = {
  id: '22222222-2222-2222-2222-222222222222', name: 'Latte', description: '',
  priceAmount: 6, category: 'drinks', sortOrder: 0, isAvailable: true, optionSchema: {}, photoAssetID: null,
  createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
}

type MockReply = { status?: number; body?: unknown }
let requests: Array<{ path: string; method: string; body: unknown }>
let reply: (path: string, method: string, body: unknown) => MockReply

function page(path = `/admin/sessions/${sessionID}/menu`) {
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
    const body = init?.body instanceof FormData ? init.body : init?.body ? JSON.parse(String(init.body)) as unknown : null
    requests.push({ path, method, body })
    expect(init?.credentials).toBe('include')
    const result = reply(path, method, body)
    return new Response(result.body === undefined ? null : JSON.stringify(result.body), {
      status: result.status ?? 200,
      headers: result.body === undefined ? undefined : { 'Content-Type': 'application/json' },
    })
  }))
})

afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

describe('admin menu', () => {
  it('adds customizations and options and edits existing items without crypto.randomUUID', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('crypto', { getRandomValues: crypto.getRandomValues.bind(crypto) })
    reply = (path, method) => path === menuPath && method === 'GET'
      ? { body: [{ ...item, optionSchema: { milk: ['oat', 'whole'] } }] }
      : { status: 404 }
    page()
    await screen.findByRole('heading', { name: 'Latte' })
    await user.click(screen.getByRole('button', { name: 'Add customization' }))
    expect(screen.getByLabelText('Customization name')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Add option' }))
    expect(screen.getByLabelText('Option 2')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByLabelText('Customization name')).toHaveValue('milk')
    expect(screen.getByLabelText('Default option')).toHaveDisplayValue('oat')
  })

  it('creates multiple customizations with selected defaults and clears the editor after saving', async () => {
    const user = userEvent.setup()
    let list: MenuItem[] = []
    reply = (path, method, body) => {
      if (path === menuPath && method === 'GET') return { body: list }
      if (path === menuPath && method === 'POST') {
        list = [{ ...item, ...(body as object) }]
        return { status: 201, body: list[0] }
      }
      return { status: 404 }
    }
    page()
    await screen.findByText('No menu items yet.')
    await user.type(screen.getByLabelText('Name *'), 'Latte')
    for (const [index, name, options] of [[1, 'milk', ['whole', 'oat']], [2, 'size', ['small', 'large']]] as const) {
      await user.click(screen.getByRole('button', { name: 'Add customization' }))
      const group = within(screen.getByRole('group', { name: `Customization ${index}` }))
      await user.type(group.getByLabelText('Customization name'), name)
      await user.type(group.getByLabelText('Option 1'), options[0])
      await user.click(group.getByRole('button', { name: 'Add option' }))
      await user.type(group.getByLabelText('Option 2'), options[1])
      await user.selectOptions(group.getByLabelText('Default option'), group.getByRole('option', { name: options[1] }))
    }
    await user.click(screen.getByRole('button', { name: 'Create item' }))
    expect(await screen.findByText('Menu item created.')).toBeInTheDocument()
    expect(requests.find(({ method }) => method === 'POST')?.body).toMatchObject({ optionSchema: { milk: ['oat', 'whole'], size: ['large', 'small'] } })
    expect(screen.queryByLabelText('Customization name')).not.toBeInTheDocument()
  })

  it('loads existing defaults, preserves them through renames, and removes options and customizations', async () => {
    const user = userEvent.setup()
    let list = [{ ...item, optionSchema: { milk: ['oat', 'whole'], size: ['small', 'large'] } }]
    reply = (path, method, body) => {
      if (path === menuPath && method === 'GET') return { body: list }
      if (path === `${menuPath}/${item.id}` && method === 'PATCH') {
        list = [{ ...list[0], ...(body as object) }]
        return { body: list[0] }
      }
      return { status: 404 }
    }
    page()
    await screen.findByRole('heading', { name: 'Latte' })
    await user.click(screen.getByRole('button', { name: 'Edit' }))
    const milk = within(screen.getByRole('group', { name: 'Customization 1' }))
    expect(milk.getByLabelText('Default option')).toHaveDisplayValue('oat')
    await user.clear(milk.getByLabelText('Option 1'))
    await user.type(milk.getByLabelText('Option 1'), 'almond')
    expect(milk.getByLabelText('Default option')).toHaveDisplayValue('almond')
    await user.click(milk.getByRole('button', { name: 'Remove option 1' }))
    expect(milk.getByLabelText('Default option')).toHaveDisplayValue('whole')
    await user.click(within(screen.getByRole('group', { name: 'Customization 2' })).getByRole('button', { name: 'Remove customization' }))
    await user.click(screen.getByRole('button', { name: 'Save item' }))
    expect(await screen.findByText('Menu item saved.')).toBeInTheDocument()
    expect(requests.filter(({ method }) => method === 'PATCH').at(-1)?.body).toMatchObject({ optionSchema: { milk: ['whole'] } })
    await user.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByLabelText('Default option')).toHaveDisplayValue('whole')
    await user.click(screen.getByRole('button', { name: 'Remove customization' }))
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    await user.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByLabelText('Option 1')).toHaveValue('whole')
    await user.click(screen.getByRole('button', { name: 'Remove customization' }))
    await user.click(screen.getByRole('button', { name: 'Save item' }))
    await screen.findByText('Menu item saved.')
    expect(requests.filter(({ method }) => method === 'PATCH').at(-1)?.body).toMatchObject({ optionSchema: {} })
  })

  it('uploads, replaces, and removes a photo while keeping the current one on error', async () => {
    let list = [item]
    let fail = true
    const photoPath = `${menuPath}/${item.id}/photo`
    reply = (path, method, body) => {
      if (path === menuPath && method === 'GET') return { body: list }
      if (path === photoPath && method === 'POST') {
        if (fail) return { status: 415, body: { error: { message: 'Unsupported photo' } } }
        expect(body).toBeInstanceOf(FormData)
        expect((body as FormData).get('photo')).toBeInstanceOf(File)
        list = [{ ...list[0], photoAssetID: list[0].photoAssetID ? 'photo-2' : 'photo-1' }]
        return { status: 201, body: { asset: { id: list[0].photoAssetID, contentType: 'image/jpeg', byteSize: 3 }, menuItem: list[0] } }
      }
      if (path === photoPath && method === 'DELETE') {
        list = [{ ...list[0], photoAssetID: null }]
        return { body: list[0] }
      }
      return { status: 404 }
    }
    page()
    const card = (await screen.findByRole('heading', { name: 'Latte' })).closest('article')!
    const input = () => within(card).getByLabelText('Add photo for Latte') as HTMLInputElement
    fireEvent.change(input(), { target: { files: [new File(['bad'], 'bad.jpg', { type: 'image/jpeg' })] } })
    expect(await within(card).findByText('Unsupported photo')).toBeInTheDocument()
    expect(within(card).getByRole('img', { name: 'Latte has no photo' })).toBeInTheDocument()
    fail = false
    fireEvent.change(input(), { target: { files: [new File(['one'], 'one.jpg', { type: 'image/jpeg' })] } })
    await waitFor(() => expect(within(card).getByRole('img', { name: 'Latte' })).toHaveAttribute('src', expect.stringContaining('photo-1')))
    fireEvent.change(within(card).getByLabelText('Replace photo for Latte'), { target: { files: [new File(['two'], 'two.jpg', { type: 'image/jpeg' })] } })
    await waitFor(() => expect(within(card).getByRole('img', { name: 'Latte' })).toHaveAttribute('src', expect.stringContaining('photo-2')))
    fireEvent.click(within(card).getByRole('button', { name: 'Remove photo' }))
    await waitFor(() => expect(within(card).getByRole('img', { name: 'Latte has no photo' })).toBeInTheDocument())
    expect(requests.filter((entry) => entry.path === photoPath && entry.method === 'POST')).toHaveLength(3)
  })

  it('creates a priced item, edits options, changes availability, and reflects a soft delete', async () => {
    const user = userEvent.setup()
    let list: MenuItem[] = []
    reply = (path, method, body) => {
      if (path === menuPath && method === 'GET') return { body: list }
      if (path === menuPath && method === 'POST') {
        list = [{ ...item, ...(body as object) }]
        return { status: 201, body: list[0] }
      }
      if (path === `${menuPath}/${item.id}` && method === 'PATCH') {
        list = [{ ...list[0], ...(body as object) }]
        return { body: list[0] }
      }
      if (path === `${menuPath}/${item.id}` && method === 'DELETE') {
        list = [{ ...list[0], isAvailable: false }]
        return { body: list[0] }
      }
      return { status: 404 }
    }
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    page()
    expect(await screen.findByText('No menu items yet.')).toBeInTheDocument()
    await user.type(screen.getByLabelText('Name *'), 'Latte')
    await user.clear(screen.getByLabelText('Price in points *'))
    await user.type(screen.getByLabelText('Price in points *'), '6')
    await user.click(screen.getByRole('button', { name: 'Create item' }))
    const card = (await screen.findByRole('heading', { name: 'Latte' })).closest('article')!
    expect(within(card).getByText('6 points')).toBeInTheDocument()
    expect(within(card).getByText('Available')).toBeInTheDocument()
    expect(requests.find((request) => request.method === 'POST')?.body).toMatchObject({ priceAmount: 6, isAvailable: true, optionSchema: {} })

    await user.click(within(card).getByRole('button', { name: 'Edit' }))
    await user.clear(screen.getByLabelText('Price in points *'))
    await user.type(screen.getByLabelText('Price in points *'), '8')
    await user.clear(screen.getByLabelText('Category *'))
    await user.type(screen.getByLabelText('Category *'), 'coffee')
    await user.click(screen.getByRole('button', { name: 'Add customization' }))
    await user.type(screen.getByLabelText('Customization name'), 'milk')
    await user.type(screen.getByLabelText('Option 1'), 'whole')
    await user.click(screen.getByRole('button', { name: 'Add option' }))
    await user.type(screen.getByLabelText('Option 2'), 'oat')
    await user.selectOptions(screen.getByLabelText('Default option'), screen.getByRole('option', { name: 'oat' }))
    await user.click(screen.getByRole('button', { name: 'Save item' }))
    expect(await within(card).findByText('8 points')).toBeInTheDocument()
    expect(within(card).getByText('coffee')).toBeInTheDocument()
    expect(requests.filter((request) => request.method === 'PATCH')[0].body).toMatchObject({ optionSchema: { milk: ['oat', 'whole'] }, priceAmount: 8 })

    await user.click(within(card).getByRole('button', { name: 'Make unavailable' }))
    expect(await within(card).findByText('Unavailable')).toBeInTheDocument()
    expect(requests.filter((request) => request.method === 'PATCH').at(-1)?.body).toEqual({ isAvailable: false })
    await user.click(within(card).getByRole('button', { name: 'Make available' }))
    expect(await within(card).findByText('Available')).toBeInTheDocument()

    await user.click(within(card).getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText('Ordered item kept as unavailable.')).toBeInTheDocument()
    expect(within(card).getByText('Unavailable')).toBeInTheDocument()
    expect(requests.filter((request) => request.path === menuPath && request.method === 'GET')).toHaveLength(6)
  })

  it('removes an unreferenced item after DELETE returns 204', async () => {
    const user = userEvent.setup()
    let list = [item]
    reply = (path, method) => {
      if (path === menuPath && method === 'GET') return { body: list }
      if (path === `${menuPath}/${item.id}` && method === 'DELETE') { list = []; return { status: 204 } }
      return { status: 404 }
    }
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    page()
    await screen.findByRole('heading', { name: 'Latte' })
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText('No menu items yet.')).toBeInTheDocument()
    expect(screen.getByText('Menu item deleted.')).toBeInTheDocument()
  })

  it('validates fields and shows list and mutation errors', async () => {
    const user = userEvent.setup()
    let listFails = true
    reply = (path, method) => {
      if (path === menuPath && method === 'GET') return listFails
        ? { status: 500, body: { error: { message: 'Menu unavailable' } } }
        : { body: [] }
      return { status: 400, body: { error: { message: 'Menu item could not be saved' } } }
    }
    page()
    expect(await screen.findByText('Menu unavailable')).toBeInTheDocument()
    listFails = false
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('No menu items yet.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Create item' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Add a menu item name')
    await user.type(screen.getByLabelText('Name *'), 'Latte')
    await user.clear(screen.getByLabelText('Price in points *'))
    await user.type(screen.getByLabelText('Price in points *'), '-1')
    await user.click(screen.getByRole('button', { name: 'Create item' }))
    expect(screen.getByRole('alert')).toHaveTextContent('non-negative whole number')
    await user.clear(screen.getByLabelText('Price in points *'))
    await user.type(screen.getByLabelText('Price in points *'), '6')
    await user.click(screen.getByRole('button', { name: 'Add customization' }))
    await user.type(screen.getByLabelText('Customization name'), 'milk')
    await user.click(screen.getByRole('button', { name: 'Create item' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Add non-empty options for milk')
    expect(requests.filter((request) => request.method === 'POST')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: 'Remove customization' }))
    await user.click(screen.getByRole('button', { name: 'Create item' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Menu item could not be saved')
  })

  it('links from session details and returns to sign in when the admin cookie expires', async () => {
    const user = userEvent.setup()
    const session: Session = {
      id: sessionID, name: 'Sunday Cafe', description: '', publicSlug: 'sunday-cafe', state: 'DRAFT',
      startsAt: null, endsAt: null, openedAt: null, closedAt: null,
      createdAt: '2026-09-25T00:00:00Z', updatedAt: '2026-09-25T00:00:00Z',
    }
    reply = (path) => path === `/api/admin/sessions/${sessionID}` ? { body: session }
      : { status: 401, body: { error: { message: 'Admin authentication required' } } }
    const router = page(`/admin/sessions/${sessionID}`)
    await user.click(await screen.findByRole('link', { name: 'Manage menu →' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/admin/login'))
    expect(await screen.findByRole('heading', { name: 'Host sign in' })).toBeInTheDocument()
  })
})
