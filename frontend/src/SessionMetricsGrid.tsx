import type { ReactNode } from 'react'
import type { SessionMetrics } from './api'
import './SessionMetricsGrid.css'

const count = (value: number) => new Intl.NumberFormat().format(value)
const credits = (value: number) => `${count(value)} ${value === 1 ? 'credit' : 'credits'}`
const drinks = (value: number) => `${count(value)} ${value === 1 ? 'drink' : 'drinks'}`
const joined = (value: string) => new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })

function MetricCard({ title, value, detail }: { title: string; value: ReactNode; detail: ReactNode }) {
  return <article className="session-metric-card"><h2>{title}</h2><strong>{value}</strong><p>{detail}</p></article>
}

export function SessionMetricsGrid({ metrics }: { metrics: SessionMetrics }) {
  const idle = !metrics.richestParticipant && !metrics.poorestParticipant && !metrics.topChallengeCompleter
    && metrics.drinksMade === 0 && !metrics.earliestParticipant && !metrics.latestParticipant
    && !metrics.biggestDrinker && !metrics.mostComplicatedOrder

  return <>
    {idle && <p className="session-metrics-empty">The cafe is just getting started. Join a challenge or place an order to bring these numbers to life.</p>}
    <div className="session-metrics-grid">
      <MetricCard title="Richest participant" value={metrics.richestParticipant?.displayName ?? 'No one yet'} detail={metrics.richestParticipant ? credits(metrics.richestParticipant.balance) : 'Balances will appear after someone joins.'} />
      <MetricCard title="Poorest participant" value={metrics.poorestParticipant?.displayName ?? 'No one yet'} detail={metrics.poorestParticipant ? credits(metrics.poorestParticipant.balance) : 'Balances will appear after someone joins.'} />
      <MetricCard title="Top challenge completer" value={metrics.topChallengeCompleter?.displayName ?? 'No one yet'} detail={metrics.topChallengeCompleter ? `${count(metrics.topChallengeCompleter.count)} ${metrics.topChallengeCompleter.count === 1 ? 'challenge' : 'challenges'} completed` : 'No challenges completed yet.'} />
      <MetricCard title="Drinks made" value={count(metrics.drinksMade)} detail={metrics.drinksMade === 0 ? 'No drinks made yet.' : drinks(metrics.drinksMade)} />
      <MetricCard title="Earliest participant" value={metrics.earliestParticipant?.displayName ?? 'No one yet'} detail={metrics.earliestParticipant ? `Joined ${joined(metrics.earliestParticipant.joinedAt)}` : 'The first arrival will appear here.'} />
      <MetricCard title="Latest participant" value={metrics.latestParticipant?.displayName ?? 'No one yet'} detail={metrics.latestParticipant ? `Joined ${joined(metrics.latestParticipant.joinedAt)}` : 'The latest arrival will appear here.'} />
      <MetricCard title="Biggest drinker" value={metrics.biggestDrinker?.displayName ?? 'No one yet'} detail={metrics.biggestDrinker ? drinks(metrics.biggestDrinker.drinkCount) : 'No drinks ordered yet.'} />
      <MetricCard title="Most complicated order" value={metrics.mostComplicatedOrder?.participantDisplayName ?? 'No one yet'} detail={metrics.mostComplicatedOrder ? <>{metrics.mostComplicatedOrder.summary}<span className="session-metric-score">Complexity score {count(metrics.mostComplicatedOrder.score)}</span></> : 'No orders placed yet.'} />
    </div>
  </>
}
