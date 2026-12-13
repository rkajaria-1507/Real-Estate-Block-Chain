# ADR 0009: Chunked uploads through the API; server-side hashing and encryption

- Status: Accepted (13 Dec 2026)

## Context

Scanned deeds and khatians are often 5–25 MB. Vercel functions reject request
bodies above 4.5 MB. The prototype streamed a single multipart body, which
fails on Vercel. The document hash is evidence: it must be computed by us.

## Decision

Three calls: create upload (declared size, type, client SHA-256 as a hint) →
`PUT` parts of at most 4 MiB → complete. On complete the server reassembles,
recomputes SHA-256, sniffs magic bytes, enforces the 25 MB cap, encrypts with
the existing AES-256-GCM envelope and writes through `blob.Store`. Parts are
stored encrypted in `blobstore.upload_part` and deleted on completion;
abandoned uploads are swept after 24 h.

## Alternatives

- **Presigned direct-to-bucket uploads (S3/R2/Supabase Storage).** Best at
  volume; needs a bucket vendor and secret keys now, and the server must still
  copy + encrypt. Chosen as the scaling step behind the same `blob.Store`.

## Consequences

- Upload throughput is bounded by function concurrency; fine for year-one
  volume. Postgres storage grows with documents; S3/R2 backend at 2 GB.
