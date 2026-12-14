# ADR 0007: Next.js web app (BFF) in `web/`, Go becomes a JSON-only API

- Status: Accepted (13 Dec 2026)
- Supersedes: the Go `html/template` portal of PR 2 and the htmx proposal in doc 05 §9

## Context

Raghav rejected the prototype UI as a generic dashboard. The product has to
be presentable to law firms, lenders and government contacts, accessible
(WCAG 2.2 AA) and interactive (chunked uploads with progress, in-browser
hashing for the public check, MFA enrolment, command search). Server-rendered
Go templates make each of these a custom JavaScript island with no component
model, no type sharing with the API, and no accessibility primitives.

## Decision

- `web/`: Next.js 16 (App Router), React 19, TypeScript strict, Tailwind CSS 4
  with project tokens, Radix primitives. Server Components fetch from the Go
  API on the server; mutations are Server Actions. The browser never calls
  the Go API directly (backend-for-frontend).
- Typed client generated from `api/openapi.yaml` (`openapi-typescript`,
  `openapi-fetch`). CI fails if the generated file is stale.
- Go keeps all domain logic and authorisation. `internal/web` is deleted.

## Alternatives

- **Keep Go templates + htmx.** Lowest tech count, but every rich interaction
  is hand-built and untyped. Rejected for product quality.
- **Next.js only (drop Go).** Rewrites ~9 k lines of tested ledger, crypto and
  workflow code. Rejected.
- **SPA (Vite) calling Go directly.** Puts tokens in browser JS and exposes the
  full API surface to the browser. Rejected in favour of BFF.

## Consequences

- Two deployables. Each is portable: `web` runs on Vercel, OpenNext
  (Cloudflare/AWS) or a Node container; `api` is a Go binary/container.
- Contract drift is the main risk; mitigated by generated types and a Go
  contract test that validates handler responses against the spec.
