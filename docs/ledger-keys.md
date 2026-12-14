# Ledger checkpoint keys

Every checkpoint (ADR 0012) is signed ES256 (ECDSA P-256, SHA-256) by one
key. Verifiers need the public half, the key id it is published under and
the period it was valid for: step 5 of `ledgerctl verify-proof` refuses a
signature made outside that period.

## Where the keys come from

- `ledger.signing_key` holds every public key that has signed a checkpoint
  (DER SubjectPublicKeyInfo, `valid_from`, `valid_to`). The worker inserts a
  key the first time it signs with it; rows are never deleted, and the only
  change allowed is closing an open `valid_to`.
- `GET /.well-known/ledger-keys.json` publishes them, with the EVM
  submitter address of each contract:

  ```json
  {"log_id":"wb-records/prod",
   "keys":[{"key_id":"ck-2026-12","alg":"ES256","public_key_pem":"-----BEGIN PUBLIC KEY-----...",
            "jwk":{"kty":"EC","crv":"P-256","x":"...","y":"...","kid":"ck-2026-12","alg":"ES256","use":"sig"},
            "valid_from":"2026-12-13T06:40:00Z","valid_to":null}],
   "evm":[{"chain_id":8453,"contract":"0x...","submitter":"0x..."}]}
  ```

  Save a copy next to every bundle you keep: `ledgerctl verify-proof
  bundle.json --keys ledger-keys.json`.

## Committed production keys

Production public keys are also committed here, so a verifier can check that
the well-known document was not swapped. None yet: the production KMS key is
created at launch (see the launch gate in [contracts/README.md](../contracts/README.md)).

| key_id | log_id | valid_from | valid_to | SHA-256 of SPKI DER |
|---|---|---|---|---|
| (none before launch) | | | | |

To add a key after creating it in KMS (ECC_NIST_P256, SIGN_VERIFY):

```sh
aws kms get-public-key --region ap-south-1 --key-id "$CHECKPOINT_KMS_KEY_ID" \
  --query PublicKey --output text | base64 -d > ck.der
openssl pkey -pubin -inform DER -in ck.der -out ck-YYYY-MM.pub.pem   # commit this file under docs/keys/
sha256sum ck.der
```

## Development and preview keys

Development keys are never committed, and private keys never are at all
(gitleaks scans every commit).

- With no `CHECKPOINT_SIGNING_KEY` and no `CHECKPOINT_KMS_KEY_ID`, each
  process makes an **ephemeral** key and logs a warning. Its public half is in
  `ledger.signing_key` and `/.well-known/ledger-keys.json` like any other,
  so local bundles verify; it is gone after a restart, and a new key id is
  published.
- For a stable preview key, generate one locally and put it only in the
  Vercel preview environment:

  ```sh
  openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out ck-preview.pem
  openssl pkey -in ck-preview.pem -pubout          # the public half, safe to share
  base64 -w0 ck-preview.pem                        # value of CHECKPOINT_SIGNING_KEY
  rm ck-preview.pem
  ```

  `APP_ENV=production` refuses `CHECKPOINT_SIGNING_KEY`.

## Rotation

1. Create the new KMS key and set `CHECKPOINT_KMS_KEY_ID` (and a new
   `CHECKPOINT_KEY_ID`) on the deployment.
2. The first checkpoint signed with it inserts its row. Close the old key:
   `UPDATE ledger.signing_key SET valid_to = now() WHERE key_id = '<old>' AND valid_to IS NULL;`
3. Commit the new public key here. Keep old keys published for ever: old
   bundles name them.
