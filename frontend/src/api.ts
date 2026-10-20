export type SessionState = 'DRAFT' | 'OPEN' | 'CLOSED' | 'ARCHIVED'

export type Session = {
  id: string
  name: string
  description: string
  publicSlug: string
  state: SessionState
  startsAt: string | null
  endsAt: string | null
  openedAt: string | null
  closedAt: string | null
  createdAt: string
  updatedAt: string
}

export type PublicSession = Pick<Session, 'id' | 'name' | 'description' | 'publicSlug' | 'state'>

export type ParticipantContext = {
  session: Pick<Session, 'id' | 'name' | 'state'>
  participant: { id: string; displayName: string }
  balance: number
  activeOrderCount: number
  maxUploadBytes: number
}

export type SessionMetrics = {
  totalCreditsSpent: number
  averageDrinkMakeSeconds: number | null
  richestParticipant: { displayName: string; balance: number } | null
  poorestParticipant: { displayName: string; balance: number } | null
  topChallengeCompleter: { displayName: string; count: number } | null
  drinksMade: number
  earliestParticipant: { displayName: string; joinedAt: string } | null
  latestParticipant: { displayName: string; joinedAt: string } | null
  biggestDrinker: { displayName: string; drinkCount: number } | null
  mostComplicatedOrder: { participantDisplayName: string; score: number; summary: string } | null
}

export type JoinParticipantResult = {
  session: ParticipantContext['session']
  participant: ParticipantContext['participant'] & { joinedAt: string }
}

export type SessionFields = {
  name: string
  description: string
  publicSlug: string
  startsAt: string | null
  endsAt: string | null
}

export type Challenge = {
  id: string
  title: string
  description: string
  rewardAmount: number
  evidenceType: 'NONE' | 'TEXT' | 'PHOTO' | 'TEXT_AND_PHOTO'
  repeatPolicy: 'ONCE_PER_PARTICIPANT' | 'REPEATABLE'
  sortOrder: number
  isActive: boolean
  createdAt: string
  updatedAt: string
}

export type ChallengeFields = Pick<Challenge, 'title' | 'description' | 'rewardAmount' | 'evidenceType' | 'repeatPolicy' | 'sortOrder' | 'isActive'>

export type MenuItem = {
  id: string
  name: string
  description: string
  priceAmount: number
  category: string
  sortOrder: number
  isAvailable: boolean
  optionSchema: Record<string, string[]>
  photoAssetID: string | null
  createdAt: string
  updatedAt: string
}

export type MenuItemFields = Pick<MenuItem, 'name' | 'description' | 'priceAmount' | 'category' | 'sortOrder' | 'isAvailable' | 'optionSchema'>

export type OrderSelection = { menuItemID: string; quantity: number; customizations: Record<string, string> }
export type PlacedOrder = { id: string; status: 'PLACED'; totalAmount: number; queuePosition: number; placedAt: string }
export type PlaceOrderResult = { order: PlacedOrder; balance: number }
export type MyOrder = Omit<PlacedOrder, 'status'> & {
  status: 'PLACED' | 'IN_PROGRESS' | 'READY' | 'CANCELLED'
  items: Array<{ menuItemName: string; unitPriceAmount: number; quantity: number; customizations: Record<string, string> }>
}

export type OrderStatus = MyOrder['status']
export type AdminOrder = Omit<MyOrder, 'status'> & {
  participant: { id: string; displayName: string }
  status: OrderStatus
  note: string
  inProgressAt: string | null
  readyAt: string | null
  cancelledAt: string | null
  updatedAt: string
}

export type UpdatedOrder = Omit<AdminOrder, 'participant' | 'items'> & { participantID: string }

export type ParticipantChallenge = Pick<Challenge, 'id' | 'title' | 'description' | 'rewardAmount' | 'evidenceType' | 'repeatPolicy'> & { completed: boolean }

export type ChallengeCompletionHistory = {
  id: string
  challengeID: string
  challengeTitle: string
  completedAt: string
  earnedAmount: number
  photoAssetID: string | null
}

export type ChallengeCompletion = {
  completion: { id: string; completedAt: string; photoAssetID: string | null }
  ledgerEntry: { id: string; amount: number } | null
  balance: number
}

export type SessionPhoto = {
  assetID: string
  completionID: string
  challengeID: string
  challengeTitle: string
  uploadedBy: string
  createdAt: string
  previewURL: string
  contentURL: string
  hidden?: boolean
}

export type SessionPhotoPage = { items: SessionPhoto[]; nextCursor: string | null }
export type PhotoDeletion = { assetID: string; deleted: true; cleanupPending: boolean }

export type ParticipantSummary = {
  id: string
  displayName: string
  isActive: boolean
  balance: number
  challengeCompletionCount: number
  orderCount: number
  joinedAt: string
  lastSeenAt: string
}

export type AdminParticipantRecord = Pick<ParticipantSummary, 'id' | 'displayName' | 'isActive' | 'joinedAt' | 'lastSeenAt'>
export type ParticipantChallengeResponses = {
  challengeID: string
  challengeTitle: string
  evidenceType: Challenge['evidenceType']
  completionCount: number
  responses?: Array<{
    id: string
    completedAt: string
    response: { text?: string }
    photoAssetID: string | null
    photoHidden?: boolean
    photoUnavailable?: boolean
  }>
}
export type AdminLedgerAdjustment = {
  ledgerEntry: { id: string; amount: number; reason: 'ADMIN_ADJUSTMENT'; note: string; createdAt: string }
  balance: number
}
export type AdminLedgerEntry = {
  id: string
  amount: number
  reason: 'CHALLENGE_REWARD' | 'ORDER_SPEND' | 'ADMIN_ADJUSTMENT' | 'ORDER_REFUND'
  note: string
  createdAt: string
}

export class ApiError extends Error {
  status: number
  code?: string

  constructor(status: number, message: string, code?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

async function requestResponse(path: string, init: RequestInit = {}): Promise<Response> {
  const response = await fetch(path, {
    ...init,
    credentials: 'include',
    headers: {
      ...(typeof init.body === 'string' ? { 'Content-Type': 'application/json' } : {}),
      ...init.headers,
    },
  })

  if (!response.ok) {
    const body = await response.json().catch(() => null) as { error?: { code?: string; message?: string } } | null
    if (response.status === 401 && path.startsWith('/api/admin/') && path !== '/api/admin/login') {
      window.dispatchEvent(new Event('admin-auth-expired'))
    }
    throw new ApiError(response.status, body?.error?.message || `Request failed (${response.status})`, body?.error?.code)
  }

  return response
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await requestResponse(path, init)
  return response.status === 204 ? undefined as T : response.json() as Promise<T>
}

async function downloadPhotos(path: string, selection: { assetIDs: string[] } | { all: true }): Promise<Blob> {
  const response = await requestResponse(path, { method: 'POST', body: JSON.stringify(selection) })
  return response.blob()
}

export const api = {
  login: (tenantSlug: string, passcode: string) => request<{ tenant: { id: string; slug: string; name: string } }>(
    '/api/admin/login', { method: 'POST', body: JSON.stringify({ tenantSlug, passcode }) },
  ),
  logout: () => request<void>('/api/admin/logout', { method: 'POST' }),
  listSessions: () => request<Session[]>('/api/admin/sessions'),
  createSession: (fields: SessionFields) => request<Session>(
    '/api/admin/sessions', { method: 'POST', body: JSON.stringify(fields) },
  ),
  getSession: (id: string) => request<Session>(`/api/admin/sessions/${encodeURIComponent(id)}`),
  getAdminMetrics: (sessionID: string) => request<SessionMetrics>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/metrics`,
  ),
  updateSession: (id: string, fields: SessionFields) => request<Session>(
    `/api/admin/sessions/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(fields) },
  ),
  openSession: (id: string) => request<Session>(`/api/admin/sessions/${encodeURIComponent(id)}/open`, { method: 'POST' }),
  closeSession: (id: string) => request<Session>(`/api/admin/sessions/${encodeURIComponent(id)}/close`, { method: 'POST' }),
  listAdminChallenges: (sessionID: string) => request<Challenge[]>(`/api/admin/sessions/${encodeURIComponent(sessionID)}/challenges`),
  listAdminParticipants: (sessionID: string) => request<ParticipantSummary[]>(`/api/admin/sessions/${encodeURIComponent(sessionID)}/participants`),
  createAdminParticipant: (sessionID: string, displayName: string) => request<AdminParticipantRecord>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/participants`,
    { method: 'POST', body: JSON.stringify({ displayName }) },
  ),
  renameAdminParticipant: (sessionID: string, participantID: string, displayName: string) => request<AdminParticipantRecord>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/participants/${encodeURIComponent(participantID)}`,
    { method: 'PATCH', body: JSON.stringify({ displayName }) },
  ),
  setAdminParticipantActive: (sessionID: string, participantID: string, active: boolean) => request<AdminParticipantRecord>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/participants/${encodeURIComponent(participantID)}/${active ? 'reactivate' : 'deactivate'}`,
    { method: 'POST' },
  ),
  createAdminLedgerAdjustment: (sessionID: string, participantID: string, amount: number, note: string) => request<AdminLedgerAdjustment>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/participants/${encodeURIComponent(participantID)}/ledger-adjustments`,
    { method: 'POST', body: JSON.stringify({ amount, note }) },
  ),
  listAdminParticipantLedger: (sessionID: string, participantID: string) => request<AdminLedgerEntry[]>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/participants/${encodeURIComponent(participantID)}/ledger-adjustments`,
  ),
  listAdminParticipantChallengeResponses: (sessionID: string, participantID: string) => request<ParticipantChallengeResponses[]>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/participants/${encodeURIComponent(participantID)}/challenge-responses`,
  ),
  listAdminOrders: (sessionID: string) => request<AdminOrder[]>(`/api/admin/sessions/${encodeURIComponent(sessionID)}/orders`),
  updateAdminOrderStatus: (sessionID: string, orderID: string, status: OrderStatus) => request<UpdatedOrder>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/orders/${encodeURIComponent(orderID)}/status`,
    { method: 'PATCH', body: JSON.stringify({ status }) },
  ),
  createAdminChallenge: (sessionID: string, fields: ChallengeFields) => request<Challenge>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/challenges`, { method: 'POST', body: JSON.stringify(fields) },
  ),
  updateAdminChallenge: (sessionID: string, challengeID: string, fields: Partial<ChallengeFields>) => request<Challenge>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/challenges/${encodeURIComponent(challengeID)}`, { method: 'PATCH', body: JSON.stringify(fields) },
  ),
  deleteAdminChallenge: (sessionID: string, challengeID: string) => request<Challenge | undefined>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/challenges/${encodeURIComponent(challengeID)}`, { method: 'DELETE' },
  ),
  listAdminMenu: (sessionID: string) => request<MenuItem[]>(`/api/admin/sessions/${encodeURIComponent(sessionID)}/menu`),
  listAdminPhotos: (sessionID: string, options: { limit?: number; cursor?: string; visibleOnly?: boolean } = {}) => {
    const query = new URLSearchParams()
    if (options.limit !== undefined) query.set('limit', String(options.limit))
    if (options.cursor) query.set('cursor', options.cursor)
    if (options.visibleOnly) query.set('visible', '1')
    return request<SessionPhotoPage>(`/api/admin/sessions/${encodeURIComponent(sessionID)}/photos${query.size ? `?${query}` : ''}`)
  },
  downloadAdminPhotos: (sessionID: string, selection: { assetIDs: string[] } | { all: true }) =>
    downloadPhotos(`/api/admin/sessions/${encodeURIComponent(sessionID)}/photos/downloads`, selection),
  setAdminPhotoHidden: (sessionID: string, assetID: string, hidden: boolean) => request<{ assetID: string; hidden: boolean }>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/photos/${encodeURIComponent(assetID)}`,
    { method: 'PATCH', body: JSON.stringify({ hidden }) },
  ),
  deleteAdminPhoto: (sessionID: string, assetID: string) => request<PhotoDeletion>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/photos/${encodeURIComponent(assetID)}`,
    { method: 'DELETE' },
  ),
  createAdminMenuItem: (sessionID: string, fields: MenuItemFields) => request<MenuItem>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/menu`, { method: 'POST', body: JSON.stringify(fields) },
  ),
  updateAdminMenuItem: (sessionID: string, itemID: string, fields: Partial<MenuItemFields>) => request<MenuItem>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/menu/${encodeURIComponent(itemID)}`, { method: 'PATCH', body: JSON.stringify(fields) },
  ),
  deleteAdminMenuItem: (sessionID: string, itemID: string) => request<MenuItem | undefined>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/menu/${encodeURIComponent(itemID)}`, { method: 'DELETE' },
  ),
  uploadAdminMenuPhoto: (sessionID: string, itemID: string, photo: File) => {
    const body = new FormData()
    body.append('photo', photo)
    return request<{ asset: { id: string; contentType: string; byteSize: number }; menuItem: MenuItem }>(
      `/api/admin/sessions/${encodeURIComponent(sessionID)}/menu/${encodeURIComponent(itemID)}/photo`, { method: 'POST', body },
    )
  },
  removeAdminMenuPhoto: (sessionID: string, itemID: string) => request<MenuItem>(
    `/api/admin/sessions/${encodeURIComponent(sessionID)}/menu/${encodeURIComponent(itemID)}/photo`, { method: 'DELETE' },
  ),
  getPublicSession: (slug: string) => request<PublicSession>(`/api/public/sessions/${encodeURIComponent(slug)}`),
  joinParticipant: (slug: string, displayName: string) => request<JoinParticipantResult>(
    `/api/public/sessions/${encodeURIComponent(slug)}/participants`,
    { method: 'POST', body: JSON.stringify({ displayName }) },
  ),
  getParticipantContext: (sessionID: string) => request<ParticipantContext>(
    `/api/sessions/${encodeURIComponent(sessionID)}/me`,
  ),
  getParticipantMetrics: (sessionID: string) => request<SessionMetrics>(
    `/api/sessions/${encodeURIComponent(sessionID)}/metrics`,
  ),
  listParticipantChallenges: (sessionID: string) => request<ParticipantChallenge[]>(
    `/api/sessions/${encodeURIComponent(sessionID)}/challenges`,
  ),
  listParticipantCompletionHistory: (sessionID: string) => request<ChallengeCompletionHistory[]>(
    `/api/sessions/${encodeURIComponent(sessionID)}/challenges/completions/mine`,
  ),
  listParticipantMenu: (sessionID: string) => request<MenuItem[]>(
    `/api/sessions/${encodeURIComponent(sessionID)}/menu`,
  ),
  listParticipantPhotos: (sessionID: string, options: { limit?: number; cursor?: string } = {}) => {
    const query = new URLSearchParams()
    if (options.limit !== undefined) query.set('limit', String(options.limit))
    if (options.cursor) query.set('cursor', options.cursor)
    return request<SessionPhotoPage>(`/api/sessions/${encodeURIComponent(sessionID)}/photos${query.size ? `?${query}` : ''}`)
  },
  downloadParticipantPhotos: (sessionID: string, selection: { assetIDs: string[] } | { all: true }) =>
    downloadPhotos(`/api/sessions/${encodeURIComponent(sessionID)}/photos/downloads`, selection),
  placeOrder: (sessionID: string, items: OrderSelection[], note: string) => request<PlaceOrderResult>(
    `/api/sessions/${encodeURIComponent(sessionID)}/orders`,
    { method: 'POST', body: JSON.stringify({ items, note }) },
  ),
  listMyOrders: (sessionID: string, activeOnly = false) => request<MyOrder[]>(
    `/api/sessions/${encodeURIComponent(sessionID)}/orders/mine${activeOnly ? '?active=true' : ''}`,
  ),
  completeChallenge: (sessionID: string, challengeID: string, response: { text?: string }) => request<ChallengeCompletion>(
    `/api/sessions/${encodeURIComponent(sessionID)}/challenges/${encodeURIComponent(challengeID)}/completions`,
    { method: 'POST', body: JSON.stringify({ response }) },
  ),
  completePhotoChallenge: (sessionID: string, challengeID: string, response: { text?: string }, photo: File, idempotencyKey: string) => {
    const body = new FormData()
    body.append('response', JSON.stringify(response))
    body.append('photo', photo)
    return request<ChallengeCompletion>(
      `/api/sessions/${encodeURIComponent(sessionID)}/challenges/${encodeURIComponent(challengeID)}/completions`,
      { method: 'POST', body, headers: { 'Idempotency-Key': idempotencyKey } },
    )
  },
}

export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : 'Something went wrong. Please try again.'
}

export function isUnauthorized(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401
}
