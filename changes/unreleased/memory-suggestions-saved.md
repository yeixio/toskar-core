### Added

- Memory: when something you said would change a memory you saved
  yourself, Toskar suggests the change on the Memory page instead of
  dropping it. Accept makes it, and it can be undone; Dismiss turns it
  down (#1589).
- API: `POST /api/v1/memory/changes/{id}/accept` and `/dismiss`, and
  `MemoryChange.status` `suggested` and `dismissed` (contract 1.152).

### Fixed

- Members can turn their own learning on and off, undo a learned change,
  and go back to yesterday's memory; those were Admin-only by mistake.
