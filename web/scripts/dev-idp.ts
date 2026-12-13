// Local development helper: serves the test JWKS and prints a token for a seeded member.
// Usage: node scripts/dev-idp.ts [subject]   (e.g. seed-advocate, seed-reviewer)
import { IDP_ISSUER, mintToken, startIdp } from '../e2e/support/idp.ts';

const sub = process.argv[2] ?? 'seed-advocate';
await startIdp().catch(() => console.log('JWKS already being served'));
console.log(`issuer ${IDP_ISSUER}`);
console.log(`dalil_e2e_token=${await mintToken(sub, { ttlSeconds: 12 * 3600 })}`);
