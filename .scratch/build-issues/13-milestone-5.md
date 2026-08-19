## Goal

Implement the active drink queue and order status lifecycle.

## Scope

- Admin/barista queue endpoint and UI.
- Legal order status transitions with timestamps.
- Participant order tracking polling.
- Active queue filters for placed/in-progress/ready orders.

## Acceptance criteria

- New orders appear on barista queue without page reload after polling.
- Barista can move order `PLACED -> IN_PROGRESS -> READY -> SERVED`.
- Participant sees order status update by polling.
- Cancelled/served orders leave active queue.
