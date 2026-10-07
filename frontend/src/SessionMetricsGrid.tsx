import type { ReactNode } from 'react'
import { Card } from '@heroui/react'
import type { SessionMetrics } from './api'
import './SessionMetricsGrid.css'

const count = (value: number) => new Intl.NumberFormat().format(value)
const duration = (seconds: number) => {
  const rounded = Math.round(seconds)
  const minutes = Math.floor(rounded / 60)
  const remainder = rounded % 60
  return minutes === 0 ? `${count(remainder)}s` : `${count(minutes)}m ${count(remainder)}s`
}
const joined = (value: string) => new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
const arrivalTime = (value?: string) => value ? new Date(value).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' }) : '—'

type MetricIconName = 'balance' | 'challenge' | 'drink' | 'arrival' | 'order'
function MetricIcon({ name }: { name: MetricIconName }) {
  const paths = {
    balance: <><rect x="3" y="5" width="18" height="15" rx="3" /><path d="M3 9h18M16 14h2" /></>,
    challenge: <path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2L12 17.3l-5.6 2.9 1.1-6.2L3 9.6l6.2-.9Z" />,
    drink: <><path d="M4 7h12v7a6 6 0 0 1-12 0ZM16 8h2a3 3 0 0 1 0 6h-2M8 2v2M12 2v2" /></>,
    arrival: <><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" /></>,
    order: <><path d="M6 3h12v18l-3-2-3 2-3-2-3 2ZM9 8h6M9 12h6" /></>,
  }
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{paths[name]}</svg>
}

function MetricCard({ title, value, unit, person, detail, icon, tone = 'accent' }: {
  title: string; value: string; unit?: string; person?: string; detail?: ReactNode; icon: MetricIconName; tone?: 'accent' | 'success' | 'warning' | 'danger'
}) {
  return <article className="session-metric-panel" aria-label={title}>
    <Card className="session-metric-card" data-tone={tone}>
      <Card.Header className="session-metric-header"><Card.Title role="heading" aria-level={2}>{title}</Card.Title><span className="session-metric-icon"><MetricIcon name={icon} /></span></Card.Header>
      <Card.Content><div className="session-metric-value" role="group" aria-label={`${value}${unit ? ` ${unit}` : ''}`}><strong>{value}</strong>{unit && <span>{unit}</span>}</div></Card.Content>
      <Card.Footer className="session-metric-footer">{person && <p className="session-metric-person">{person}</p>}{detail && <Card.Description>{detail}</Card.Description>}</Card.Footer>
    </Card>
  </article>
}

export function SessionMetricsGrid({ metrics }: { metrics: SessionMetrics }) {
  const idle = !metrics.richestParticipant && !metrics.poorestParticipant && !metrics.topChallengeCompleter
    && metrics.drinksMade === 0 && !metrics.earliestParticipant && !metrics.latestParticipant
    && !metrics.biggestDrinker && !metrics.mostComplicatedOrder
    && metrics.totalCreditsSpent === 0 && metrics.averageDrinkMakeSeconds === null
  const rich = metrics.richestParticipant
  const poor = metrics.poorestParticipant
  const completer = metrics.topChallengeCompleter
  const drinker = metrics.biggestDrinker
  const complicated = metrics.mostComplicatedOrder

  return <>
    {idle && <p className="session-metrics-empty">The cafe is just getting started. Join a challenge or place an order to bring these numbers to life.</p>}
    <div className="session-metrics-grid">
      <MetricCard title="Richest participant" icon="balance" tone={rich && rich.balance < 0 ? 'danger' : 'success'} value={rich ? count(rich.balance) : '—'} unit={rich ? rich.balance === 1 ? 'credit' : 'credits' : undefined} person={rich?.displayName ?? 'No one yet'} detail={!rich && 'Balances will appear after someone joins.'} />
      <MetricCard title="Poorest participant" icon="balance" tone={poor && poor.balance < 0 ? 'danger' : 'warning'} value={poor ? count(poor.balance) : '—'} unit={poor ? poor.balance === 1 ? 'credit' : 'credits' : undefined} person={poor?.displayName ?? 'No one yet'} detail={!poor && 'Balances will appear after someone joins.'} />
      <MetricCard title="Top challenge completer" icon="challenge" value={completer ? count(completer.count) : '—'} unit={completer ? `${completer.count === 1 ? 'challenge' : 'challenges'} completed` : undefined} person={completer?.displayName ?? 'No one yet'} detail={!completer && 'No challenges completed yet.'} />
      <MetricCard title="Drinks made" icon="drink" tone="success" value={count(metrics.drinksMade)} unit={metrics.drinksMade === 1 ? 'drink' : 'drinks'} detail={metrics.drinksMade === 0 ? 'No drinks made yet.' : 'Completed by the barista'} />
      <MetricCard title="Total credits spent" icon="balance" value={count(metrics.totalCreditsSpent)} unit={metrics.totalCreditsSpent === 1 ? 'credit' : 'credits'} detail={metrics.totalCreditsSpent === 0 ? 'No credits spent yet.' : 'Credits used to place orders'} />
      <MetricCard title="Average drink-making time" icon="arrival" value={metrics.averageDrinkMakeSeconds === null ? '—' : duration(metrics.averageDrinkMakeSeconds)} detail={metrics.averageDrinkMakeSeconds === null ? 'No timed drinks made yet.' : 'Order placed → ready, including queue time'} />
      <MetricCard title="Earliest participant" icon="arrival" value={arrivalTime(metrics.earliestParticipant?.joinedAt)} person={metrics.earliestParticipant?.displayName ?? 'No one yet'} detail={metrics.earliestParticipant ? `Joined ${joined(metrics.earliestParticipant.joinedAt)}` : 'The first arrival will appear here.'} />
      <MetricCard title="Latest participant" icon="arrival" value={arrivalTime(metrics.latestParticipant?.joinedAt)} person={metrics.latestParticipant?.displayName ?? 'No one yet'} detail={metrics.latestParticipant ? `Joined ${joined(metrics.latestParticipant.joinedAt)}` : 'The latest arrival will appear here.'} />
      <MetricCard title="Biggest drinker" icon="drink" value={drinker ? count(drinker.drinkCount) : '—'} unit={drinker ? drinker.drinkCount === 1 ? 'drink' : 'drinks' : undefined} person={drinker?.displayName ?? 'No one yet'} detail={!drinker && 'No drinks ordered yet.'} />
      <MetricCard title="Most complicated order" icon="order" tone="warning" value={complicated ? count(complicated.score) : '—'} unit={complicated ? 'complexity score' : undefined} person={complicated?.participantDisplayName ?? 'No one yet'} detail={complicated?.summary ?? 'No orders placed yet.'} />
    </div>
  </>
}
