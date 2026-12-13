## What and why

<!-- One paragraph: the change and the reason for it. Link the issue or doc. -->

## How it was tested

<!-- Commands run, screens checked, preview URL. -->

## Risk and rollback

- [ ] Adds or changes a database migration (migrations are forward-only: a fix is a new file)
- [ ] Changes auth, permissions, RLS, or anything handling personal data
- [ ] Needs a new environment variable or secret (added in Vercel for Preview and Production)
- [ ] Changes the ledger or chaincode contract

Rollback: <!-- "revert the PR" is fine when true; say so if a migration makes it not true. -->
