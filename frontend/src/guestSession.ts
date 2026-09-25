export type GuestSessionReference = { sessionID: string; publicSlug: string }

const storageKey = 'cafe_contigo_guest_session'

export function rememberGuestSession(reference: GuestSessionReference) {
  try { window.localStorage.setItem(storageKey, JSON.stringify(reference)) } catch { /* Storage may be disabled. */ }
}

export function readGuestSession(): GuestSessionReference | null {
  try {
    const value = JSON.parse(window.localStorage.getItem(storageKey) || 'null') as GuestSessionReference | null
    return value && typeof value.sessionID === 'string' && typeof value.publicSlug === 'string' ? value : null
  } catch { return null }
}
