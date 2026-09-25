import { Link } from '@tanstack/react-router'
import { readGuestSession } from './guestSession'
import './AdminPages.css'

// The participant dashboard is completed in issue #49.
export function GuestDashboardPage() {
  const session = readGuestSession()
  return <main className="guest-page"><section className="guest-card">
    <p className="eyebrow">Cafe Contigo</p>
    <h1>Your cafe</h1>
    <p>You’re signed in. Your dashboard is on its way.</p>
    {session && <Link to="/s/$publicSlug" params={{ publicSlug: session.publicSlug }}>Back to {session.publicSlug}</Link>}
  </section></main>
}
