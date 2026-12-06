# Command dashboard (web)

The operator-facing dashboard for the National Security Platform: Next.js 15 (App Router), React 19, TanStack Query and Tailwind.

## Screens

| Path | Section | Roles |
| --- | --- | --- |
| `/strategic` | National overview, safety index, public tips, missing persons | Strategic planner, admin |
| `/intelligence` | Alert triage table, map, public tips, evidence ledger | Intelligence analyst, system admin, admin |
| `/tactical` | Incident queue, live map, nearest assets, missions, public warnings | Tactical commander, admin |
| `/agency/portal` | Agency fleet, sector picture, incidents | Agency officer, admin |
| `/access` | Users and clearance, roles, agencies, audit log | Security officer, admin |
| `/system` | Service health and security scans | System admin, admin |

`/` sends each user to the first section their role allows. Role-to-section rules live in `lib/roles.ts` and are enforced twice: by `middleware.ts` (no page renders for the wrong role) and by the core API on every request. Action buttons (verify, classify, assign, broadcast) only appear for roles the API accepts them from.

## Principles

- **Real data only.** Every number on screen is computed from an API response (`lib/stats.ts`) or shown as “—”. Nothing is simulated. When the alerts endpoint returns its 50-report window, the overview says so.
- **Honest states.** Loading, empty, error, redacted (above your clearance) and encrypted-at-rest content each have their own clear state.
- **Readable under pressure.** Minimum text size is 12 px; priority is conveyed by colour *and* label; tabular numbers use a monospace face.
- **Accountable.** Classification banner for the session, an optional identity watermark, 30-minute idle sign-out, and confirmation dialogs for actions that reach the public or change someone’s clearance.

## Structure

```
app/
  (console)/          signed-in workspace (shared shell)
    strategic/ intelligence/ tactical/ agency/portal/ access/ system/
  login/ request-access/
components/
  ui/                 design-system primitives (button, badge, table, tabs, dialog, drawer…)
  shell/              app shell: sidebar, top bar, ⌘K palette, live feed, banner, watermark
  maps/               NationalMap (offline SVG) and MapView (Mapbox with offline fallback)
  incidents/ ops/ registers/ charts/ auth/
lib/
  api.ts              endpoint helpers and types
  queries.ts          one React Query hook per resource (shared cache, pauses in background tabs)
  roles.ts            sections and actions per role
  format.ts stats.ts geo.ts
```

Design tokens (colours, type scale, radii) are CSS variables in `app/globals.css`, exposed to Tailwind in `tailwind.config.js`. Use the token classes (`bg-surface`, `text-fg-muted`, `text-critical`…) rather than hex values so both themes keep working.

## Live updates

`components/shell/LiveFeed.tsx` subscribes to `/api/v1/events/stream` (server-sent events, cookie-authenticated) and merges new alerts into the shared cache, so every view updates at once. Polling continues at a slow interval as a fallback.

## Maps

Set `NEXT_PUBLIC_MAPBOX_TOKEN` for street and satellite maps. Mapbox is loaded only when a token is present. Without a token, or if the map service is unreachable, views fall back to the offline national map, which plots the same incidents.

## Running

```bash
npm install --legacy-peer-deps
JWT_SECRET=<same secret as core-api> npm run dev
```

`JWT_SECRET` must match the core API: the edge middleware verifies the session cookie with it and refuses all sessions if it is missing.

The dashboard expects the API on the same origin (the nginx gateway routes `/api` and `/health`). Set `NEXT_PUBLIC_API_URL` only if the API is served elsewhere; cross-origin cookies then need matching CORS settings.

## Checks

```bash
npm run lint
npm run typecheck
npm run test:ci     # unit tests for lib/ (roles, formatting, statistics, geography)
npm run build
npm run test:e2e    # Playwright smoke tests (no backend needed)
```
