## Goal

Implement guest join/resume and participant dashboard context.

## Scope

- Public session landing route `/s/$publicSlug`.
- Participant join/resume by public slug + display name.
- Durable participant token storage/hash.
- Session-scoped `GET /api/sessions/{sessionID}/me`.
- Participant `/app/dashboard` with session, participant, balance, and active order count placeholder.
- Empty balance from ledger sum.

## Acceptance criteria

- Guest can open public link, enter name, and reach dashboard.
- Refresh/browser reopen resumes participant when token remains.
- Exact same display name resumes if token is lost.
- Duplicate exact name does not create a second participant in one session.
