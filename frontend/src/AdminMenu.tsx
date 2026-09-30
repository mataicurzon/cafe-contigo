import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@heroui/react'
import { Link, useParams } from '@tanstack/react-router'
import { api, errorMessage, type MenuItem, type MenuItemFields } from './api'
import { AdminLayout, LoadError, Loading, Notice } from './AdminPages'
import { MenuPhoto } from './MenuPhoto'

type FormFields = Omit<MenuItemFields, 'priceAmount' | 'sortOrder' | 'optionSchema'> & {
  priceAmount: string
  sortOrder: string
  optionSchema: string
}

const emptyFields: FormFields = {
  name: '', description: '', priceAmount: '0', category: 'drinks',
  sortOrder: '0', isAvailable: true, optionSchema: '{}',
}

function fieldsFromItem(item: MenuItem): FormFields {
  return {
    name: item.name, description: item.description, priceAmount: String(item.priceAmount),
    category: item.category, sortOrder: String(item.sortOrder), isAvailable: item.isAvailable,
    optionSchema: JSON.stringify(item.optionSchema, null, 2),
  }
}

function parseOptionSchema(value: string): Record<string, string[]> | null {
  try {
    const parsed: unknown = JSON.parse(value.trim() || '{}')
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return null
    for (const [name, choices] of Object.entries(parsed)) {
      if (!name.trim() || name.includes('\0') || !Array.isArray(choices) ||
        choices.some((choice) => typeof choice !== 'string' || !choice.trim() || choice.includes('\0'))) return null
    }
    return parsed as Record<string, string[]>
  } catch {
    return null
  }
}

export function AdminMenuPage() {
  const { sessionId } = useParams({ from: '/admin/sessions/$sessionId/menu' })
  return <AdminMenuScreen key={sessionId} sessionId={sessionId} />
}

function AdminMenuScreen({ sessionId }: { sessionId: string }) {
  const queryClient = useQueryClient()
  const queryKey = ['admin', 'menu', sessionId]
  const menu = useQuery({ queryKey, queryFn: () => api.listAdminMenu(sessionId) })
  const [editingID, setEditingID] = useState<string | null>(null)
  const [fields, setFields] = useState<FormFields>(emptyFields)
  const [validation, setValidation] = useState('')
  const [success, setSuccess] = useState('')
  const [photoTarget, setPhotoTarget] = useState<string | null>(null)

  function resetForm() {
    setEditingID(null)
    setFields(emptyFields)
    setValidation('')
  }

  const save = useMutation({
    mutationFn: (input: MenuItemFields) => editingID
      ? api.updateAdminMenuItem(sessionId, editingID, input)
      : api.createAdminMenuItem(sessionId, input),
    onSuccess: async () => {
      const message = editingID ? 'Menu item saved.' : 'Menu item created.'
      await queryClient.invalidateQueries({ queryKey })
      availability.reset()
      remove.reset()
      resetForm()
      setSuccess(message)
    },
  })
  const availability = useMutation({
    mutationFn: (item: MenuItem) => api.updateAdminMenuItem(sessionId, item.id, { isAvailable: !item.isAvailable }),
    onSuccess: async (_, item) => {
      await queryClient.invalidateQueries({ queryKey })
      remove.reset()
      if (editingID === item.id) resetForm()
      setSuccess(item.isAvailable ? 'Menu item made unavailable.' : 'Menu item made available.')
    },
  })
  const remove = useMutation({
    mutationFn: (item: MenuItem) => api.deleteAdminMenuItem(sessionId, item.id),
    onSuccess: async (result, item) => {
      await queryClient.invalidateQueries({ queryKey })
      availability.reset()
      if (editingID === item.id) resetForm()
      setSuccess(result ? 'Ordered item kept as unavailable.' : 'Menu item deleted.')
    },
  })
  const uploadPhoto = useMutation({
    mutationFn: ({ itemID, file }: { itemID: string; file: File }) => api.uploadAdminMenuPhoto(sessionId, itemID, file),
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey }); setSuccess('Menu photo saved.') },
  })
  const removePhoto = useMutation({
    mutationFn: (itemID: string) => api.removeAdminMenuPhoto(sessionId, itemID),
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey }); setSuccess('Menu photo removed.') },
  })
  const busy = save.isPending || availability.isPending || remove.isPending || uploadPhoto.isPending || removePhoto.isPending

  function edit(item: MenuItem) {
    setEditingID(item.id)
    setFields(fieldsFromItem(item))
    setValidation('')
    setSuccess('')
    save.reset()
    availability.reset()
    remove.reset()
    document.getElementById('menu-item-name')?.focus()
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const name = fields.name.trim()
    const category = fields.category.trim()
    const price = Number(fields.priceAmount)
    const order = Number(fields.sortOrder)
    const optionSchema = parseOptionSchema(fields.optionSchema)
    if (!name || name.includes('\0')) { setValidation('Add a menu item name.'); return }
    if (!/^\d+$/.test(fields.priceAmount) || !Number.isSafeInteger(price) || price > 2147483647) {
      setValidation('Enter a non-negative whole number of points for the price.'); return
    }
    if (!category || category.includes('\0')) { setValidation('Add a category.'); return }
    if (!/^-?\d+$/.test(fields.sortOrder) || !Number.isSafeInteger(order) || order < -2147483648 || order > 2147483647) {
      setValidation('Enter a whole number for sort order.'); return
    }
    if (!optionSchema) {
      setValidation('Options must be a JSON object with option names and arrays of non-empty text choices.'); return
    }
    setValidation('')
    setSuccess('')
    save.mutate({ name, description: fields.description, priceAmount: price, category, sortOrder: order,
      isAvailable: fields.isAvailable, optionSchema })
  }

  function confirmDelete(item: MenuItem) {
    if (window.confirm(`Delete ${item.name}? Items already used in orders will be kept as unavailable.`)) {
      setSuccess('')
      availability.reset()
      remove.mutate(item)
    }
  }

  function choosePhoto(itemID: string, file?: File) {
    if (!file) return
    setPhotoTarget(itemID)
    setSuccess('')
    uploadPhoto.reset()
    removePhoto.reset()
    uploadPhoto.mutate({ itemID, file })
  }

  return <AdminLayout>
    <Link to="/admin/sessions/$sessionId" params={{ sessionId }} className="back-link">← Session details</Link>
    <div className="page-heading"><div><p className="eyebrow">Session setup</p><h1>Menu</h1><p>Set up what guests can order with their points.</p></div><a className="heading-anchor" href="#menu-form">+ New item</a></div>
    {success && <p className="success-notice" role="status">{success}</p>}
    <div className="sessions-layout"><section aria-labelledby="menu-list-title"><div className="section-heading"><h2 id="menu-list-title">All menu items</h2>{menu.data && <span>{menu.data.length} total</span>}</div>
      {menu.isPending ? <Loading label="Loading menu…" /> : menu.isError ? <LoadError error={menu.error} retry={() => void menu.refetch()} /> : menu.data.length === 0 ? <div className="empty-panel"><h3>No menu items yet.</h3><p>Add an item to start building this session's menu.</p><a href="#menu-form">Create an item →</a></div> : <div className="menu-list">{menu.data.map((item) => <article className="menu-card" key={item.id}>
        <MenuPhoto key={item.photoAssetID ?? 'none'} className="admin-menu-photo" alt={item.name} src={item.photoAssetID ? `/api/admin/sessions/${encodeURIComponent(sessionId)}/assets/${encodeURIComponent(item.photoAssetID)}/preview` : null} />
        <div className="session-list-title"><h3>{item.name}</h3><span className={`state-badge state-badge--${item.isAvailable ? 'open' : 'closed'}`}>{item.isAvailable ? 'Available' : 'Unavailable'}</span></div>
        {item.description && <p>{item.description}</p>}
        <div className="menu-meta"><span>{item.priceAmount} points</span><span>{item.category}</span><span>Order {item.sortOrder}</span></div>
        <div className="menu-photo-actions"><label className="menu-photo-upload">{item.photoAssetID ? 'Replace photo' : 'Add photo'}<input type="file" accept="image/jpeg,image/png,image/webp" aria-label={`${item.photoAssetID ? 'Replace' : 'Add'} photo for ${item.name}`} disabled={busy} onChange={(event) => { choosePhoto(item.id, event.target.files?.[0]); event.target.value = '' }} /></label>{item.photoAssetID && <Button size="sm" variant="tertiary" onPress={() => { setPhotoTarget(item.id); setSuccess(''); removePhoto.reset(); uploadPhoto.reset(); removePhoto.mutate(item.id) }} isDisabled={busy}>Remove photo</Button>}</div>
        {photoTarget === item.id && (uploadPhoto.isPending || removePhoto.isPending) && <p role="status">Updating photo…</p>}
        {photoTarget === item.id && uploadPhoto.isError && <Notice>{errorMessage(uploadPhoto.error)}</Notice>}
        {photoTarget === item.id && removePhoto.isError && <Notice>{errorMessage(removePhoto.error)}</Notice>}
        <div className="menu-actions"><Button size="sm" variant="secondary" onPress={() => edit(item)} isDisabled={busy}>Edit</Button><Button size="sm" variant="tertiary" onPress={() => { setSuccess(''); remove.reset(); availability.mutate(item) }} isDisabled={busy}>{item.isAvailable ? 'Make unavailable' : 'Make available'}</Button><Button size="sm" variant="tertiary" onPress={() => confirmDelete(item)} isDisabled={busy}>Delete</Button></div>
      </article>)}</div>}
      {availability.isError && <Notice>{errorMessage(availability.error)}</Notice>}
      {remove.isError && <Notice>{errorMessage(remove.error)}</Notice>}
    </section>
    <section className="form-card" id="menu-form" aria-labelledby="menu-form-title"><p className="eyebrow">{editingID ? 'Update an item' : 'Add an item'}</p><h2 id="menu-form-title">{editingID ? 'Edit menu item' : 'New menu item'}</h2><p className="subtle-copy">Unavailable items stay in the admin list. Deleting an ordered item keeps it unavailable so past orders remain readable.</p>
      <form className="admin-form" onSubmit={submit} noValidate>
        <label className="field"><span>Name <b>*</b></span><input id="menu-item-name" value={fields.name} onChange={(event) => setFields({ ...fields, name: event.target.value })} /></label>
        <label className="field"><span>Description</span><textarea rows={3} value={fields.description} onChange={(event) => setFields({ ...fields, description: event.target.value })} /></label>
        <label className="field"><span>Price in points <b>*</b></span><input type="number" min="0" step="1" value={fields.priceAmount} onChange={(event) => setFields({ ...fields, priceAmount: event.target.value })} /></label>
        <label className="field"><span>Category <b>*</b></span><input value={fields.category} onChange={(event) => setFields({ ...fields, category: event.target.value })} /></label>
        <label className="field"><span>Sort order</span><input type="number" step="1" value={fields.sortOrder} onChange={(event) => setFields({ ...fields, sortOrder: event.target.value })} /><small>Lower numbers appear first.</small></label>
        <div className="field"><label htmlFor="menu-options">Options (JSON)</label><textarea id="menu-options" rows={5} spellCheck={false} value={fields.optionSchema} onChange={(event) => setFields({ ...fields, optionSchema: event.target.value })} /><small>Use option names with a list of choices, for example {'{"milk":["whole","oat"]}'}. Leave {'{}'} for no options.</small></div>
        <label className="menu-available"><input type="checkbox" checked={fields.isAvailable} onChange={(event) => setFields({ ...fields, isAvailable: event.target.checked })} /> Available to guests</label>
        {validation && <Notice>{validation}</Notice>}{save.isError && <Notice>{errorMessage(save.error)}</Notice>}
        <div className="menu-actions"><Button type="submit" variant="primary" isDisabled={busy}>{save.isPending ? 'Saving…' : editingID ? 'Save item' : 'Create item'}</Button>{editingID && <Button variant="secondary" onPress={() => { resetForm(); save.reset() }} isDisabled={busy}>Cancel</Button>}</div>
      </form>
    </section></div>
  </AdminLayout>
}
