# Cafe Contigo Context

## Glossary

- **Tenant**: The owner/workspace boundary for the application. A tenant owns sessions, admin access, menu/challenge configuration, and uploaded assets.
- **Session**: A specific cafe event hosted under a tenant. Participants, orders, challenge completions, currency ledger entries, and session metrics are scoped to a session.
- **Admin**: A person using tenant/session management tools. Initial implementation uses a shared admin passcode rather than individual admin accounts. The passcode is stored as a per-tenant hash, bootstrapped from environment configuration.
- **Participant**: A guest attending a session. Participants are session-scoped and identify themselves with a display name plus a durable browser token for re-entry.
- **Challenge**: A session task a participant can self-report as completed to earn currency. Some challenges may require text or photo evidence.
- **Currency**: Fake session money earned through challenges and spent on menu items. Currency balance is derived from append-only ledger entries.
- **Currency Ledger Entry**: An immutable record of a currency change for a participant, such as challenge reward, order spend, or admin adjustment.
- **Menu Item**: An orderable food or beverage option in a session menu.
- **Order**: A participant request for one or more menu items. Orders move through the drink queue lifecycle. Order item customizations may use flexible JSON data.
- **Drink Queue**: The barista-facing workflow for managing orders from placed through ready or cancelled.
- **Asset**: An uploaded file belonging to a tenant and session, with a purpose such as challenge photo evidence or menu imagery.
- **Challenge Photo**: Photo evidence attached to one participant's challenge completion. It can be shared in the session photo gallery without changing the completion or its reward.
- **Session Photo Gallery**: The collection of shared challenge photos from a session, available to that session's participants and admins. Menu item photos are separate.
- **Session Public Slug**: A public session identifier embedded in guest QR/link URLs. Guest requests resolve session first, then tenant through the session.
