import { Button, Card, Chip } from '@heroui/react'
import './App.css'

const CoffeeMark = () => (
  <svg
    aria-hidden="true"
    className="brand-mark"
    viewBox="0 0 48 48"
    fill="none"
  >
    <path
      d="M12 17h22v9.5A11.5 11.5 0 0 1 22.5 38h-1A9.5 9.5 0 0 1 12 28.5V17Z"
      fill="currentColor"
    />
    <path
      d="M34 21h2.5a5.5 5.5 0 0 1 0 11H33"
      stroke="currentColor"
      strokeWidth="3"
      strokeLinecap="round"
    />
    <path
      d="M19 12c-2-2.25 2-3.75 0-6M27 12c-2-2.25 2-3.75 0-6"
      stroke="currentColor"
      strokeWidth="2.5"
      strokeLinecap="round"
    />
  </svg>
)

function App() {
  return (
    <main className="app-shell">
      <nav className="topbar" aria-label="Primary navigation">
        <a className="brand" href="#top" aria-label="Cafe Contigo home">
          <span className="brand-icon">
            <CoffeeMark />
          </span>
          <span>Cafe Contigo</span>
        </a>
        <Chip color="success" variant="soft" size="sm">
          Cafe is open
        </Chip>
      </nav>

      <section className="hero-section" id="top">
        <div className="hero-copy">
          <p className="eyebrow">Coffee tastes better together</p>
          <h1>
            Good coffee.
            <br />
            Better company.
          </h1>
          <p className="hero-description">
            Join the cafe, complete a few friendly challenges, and earn your
            next drink along the way.
          </p>
          <div className="hero-actions">
            <Button variant="primary" size="lg">
              Join the cafe
            </Button>
            <Button variant="tertiary" size="lg">
              See today&rsquo;s menu
            </Button>
          </div>
        </div>

        <Card className="session-card" variant="default">
          <Card.Header>
            <div className="card-heading-row">
              <div>
                <Card.Title>Sunday Cafe</Card.Title>
                <Card.Description>Hosted by Matai</Card.Description>
              </div>
              <span className="session-time">10:00 AM</span>
            </div>
          </Card.Header>
          <Card.Content>
            <div className="balance-panel">
              <span>Your coffee balance</span>
              <strong>0 beans</strong>
              <small>Complete a challenge to earn your first drink.</small>
            </div>
            <div className="challenge-preview">
              <span className="challenge-icon" aria-hidden="true">
                ☕
              </span>
              <div>
                <strong>Say hello to someone new</strong>
                <span>Earn 5 beans</span>
              </div>
            </div>
          </Card.Content>
          <Card.Footer>
            <Button className="card-action" variant="secondary" fullWidth>
              View challenges
            </Button>
          </Card.Footer>
        </Card>
      </section>

      <footer className="page-footer">
        <span>Made for slow mornings and full cups.</span>
        <span className="footer-dot" aria-hidden="true" />
        <span>HeroUI foundation</span>
      </footer>
    </main>
  )
}

export default App
