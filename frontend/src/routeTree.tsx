import { createRootRoute, createRoute, createRouter, Outlet, redirect, type RouterHistory } from '@tanstack/react-router'
import App from './App'
import { LoginPage, SessionDetailPage, SessionsPage, PublicSessionPage } from './AdminPages'
import { AdminChallengesPage } from './AdminChallenges'
import { AdminMenuPage } from './AdminMenu'
import { AdminParticipantsPage } from './AdminParticipants'
import { AdminQueuePage } from './AdminQueue'
import { GuestDashboardPage } from './GuestDashboard'
import { GuestChallengesPage, GuestChallengeDetailPage } from './GuestChallenges'
import { GuestMenuPage, GuestMenuDetailPage } from './GuestMenu'
import { GuestCheckoutPage } from './GuestCheckout'
import { GuestOrdersPage } from './GuestOrders'
import { GuestMetricsPage } from './GuestMetrics'
import { AdminMetricsPage } from './AdminMetrics'
import { AdminPhotoGalleryPage } from './PhotoGallery'

const rootRoute = createRootRoute({ component: () => <Outlet /> })

const homeRoute = createRoute({ getParentRoute: () => rootRoute, path: '/', component: App })
const loginRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/login', component: LoginPage })
const sessionsRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/sessions', component: SessionsPage })
const sessionDetailRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/sessions/$sessionId', component: SessionDetailPage })
const adminChallengesRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/sessions/$sessionId/challenges', component: AdminChallengesPage })
const adminMenuRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/sessions/$sessionId/menu', component: AdminMenuPage })
const adminParticipantsRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/sessions/$sessionId/participants', component: AdminParticipantsPage })
const adminQueueRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/sessions/$sessionId/queue', component: AdminQueuePage })
const adminPhotosRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/sessions/$sessionId/photos', component: AdminPhotoGalleryPage })
const adminMetricsRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin/sessions/$sessionId/metrics', component: AdminMetricsPage })
const publicSessionRoute = createRoute({ getParentRoute: () => rootRoute, path: '/s/$publicSlug', component: PublicSessionPage })
const guestDashboardRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/dashboard', component: GuestDashboardPage })
const guestChallengesRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/challenges', component: GuestChallengesPage })
const guestChallengeDetailRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/challenges/$challengeId', component: GuestChallengeDetailPage })
const guestMenuRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/menu', component: GuestMenuPage })
const guestMenuDetailRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/menu/$menuItemId', component: GuestMenuDetailPage })
const guestCheckoutRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/checkout', component: GuestCheckoutPage })
const guestOrdersRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/orders', component: GuestOrdersPage })
const guestPhotosRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/photos', beforeLoad: () => { throw redirect({ to: '/app/dashboard', replace: true }) } })
const guestMetricsRoute = createRoute({ getParentRoute: () => rootRoute, path: '/app/metrics', component: GuestMetricsPage })

export function createAppRouter(history?: RouterHistory) { return createRouter({
  routeTree: rootRoute.addChildren([homeRoute, loginRoute, sessionsRoute, sessionDetailRoute, adminChallengesRoute, adminMenuRoute, adminParticipantsRoute, adminQueueRoute, adminPhotosRoute, adminMetricsRoute, publicSessionRoute, guestDashboardRoute, guestChallengesRoute, guestChallengeDetailRoute, guestMenuRoute, guestMenuDetailRoute, guestCheckoutRoute, guestOrdersRoute, guestPhotosRoute, guestMetricsRoute]),
  defaultPreload: 'intent',
  scrollRestoration: true,
  history,
}) }

export const router = createAppRouter()

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
