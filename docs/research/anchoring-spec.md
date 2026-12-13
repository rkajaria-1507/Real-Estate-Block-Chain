# Anchoring spec for the production build (from "Research blockchain design for production")

Status: recommendation, 13 Dec 2026. Full reasoning: decision memo https://claude.ai/artifact/7cYgjDqW617qL2ueFsvawS

## 1. Witnesses at launch (both stamp every checkpoint)
- RFC 3161 timestamp. Prod: a CCA-licensed Indian Certifying Authority TSA (quote needed). Dev/preview: FreeTSA or DigiCert public TSA. Go: github.com/digitorus/timestamp (verify current API in its docs).
- EVM anchor on Base. Prod: Base mainnet, chain id 8453. Dev/preview: Base Sepolia, chain id 84532. Go: github.com/ethereum/go-ethereum (ethclient, abigen bindings).
- Hyperledger Fabric: not in the launch path. Keep the Anchorer interface; Fabric adapter stays optional and disabled. Remove the committed chaincode binary (chaincode/recordanchor/recordanchor).

## 2. One checkpoint, many witnesses (refactor)
Today each Anchorer method builds its own batch ranges (ledger.anchor keyed by method), so proofs differ per witness. Change to:
1. Build a method-independent checkpoint per batch (table ledger.checkpoint).
2. Each witness stamps that checkpoint (table ledger.witness: checkpoint_id, method, status, external_ref, proof, attempts, last_error).

Checkpoint body, canonical JSON (RFC 8785 JCS):
```json
{"v":1,"log_id":"wb-records/prod","from_seq":1001,"to_seq":1500,
 "head_hash":"<hex entry_hash at to_seq>","merkle_root":"<hex RFC 6962 root over entry_hash[from..to]>",
 "entry_count":500,"prev_checkpoint_hash":"<hex or 64 zeros>","issued_at":"2026-12-13T06:40:00Z"}
```
checkpoint_hash = SHA-256(JCS(body)). Signature: ECDSA P-256 / SHA-256 by a KMS key. Public keys (with key_id, valid_from, valid_to) at /.well-known/ledger-keys.json and committed to the repo.

## 3. Contract (Solidity, non-upgradeable, no proxy)
```solidity
// SPDX-License-Identifier: Apache-2.0
pragma solidity ^0.8.24;
contract CheckpointAnchor {
    address public immutable admin;      // cold key (hardware wallet); can only rotate submitter
    address public submitter;            // hot key in KMS
    mapping(bytes32 => uint64) public anchoredAt; // checkpointHash => block.timestamp, first write wins
    event Anchored(bytes32 indexed checkpointHash, address indexed submitter, uint64 at);
    event SubmitterChanged(address indexed previous, address indexed next);
    constructor(address _admin, address _submitter) { admin = _admin; submitter = _submitter; }
    function anchor(bytes32 h) external {
        require(msg.sender == submitter, "not submitter");
        if (anchoredAt[h] != 0) return;  // idempotent retry
        anchoredAt[h] = uint64(block.timestamp);
        emit Anchored(h, msg.sender, uint64(block.timestamp));
    }
    function setSubmitter(address next) external {
        require(msg.sender == admin, "not admin");
        emit SubmitterChanged(submitter, next);
        submitter = next;
    }
}
```
No on-chain contiguity rule on purpose: a stolen hot key can only add hashes that never match a signed checkpoint; it cannot block or rewrite ours. Ordering and continuity are proven off-chain by prev_checkpoint_hash. Verify the contract source on Basescan. Get it reviewed before mainnet deploy.

EVM idempotency:
- Before sending, call anchoredAt(h); if non-zero, record and finish.
- Sign the tx, persist raw tx + tx hash + nonce in the witness row (status 'submitting') BEFORE broadcast; on retry rebroadcast the same raw tx.
- Stuck tx: replace with same nonce and higher fee; keep every tx hash tried.
- Confirmed = receipt status 1 and N>=10 L2 blocks; record block number and log index.

## 4. Cadence
vercel.json cron is daily (Hobby limit), so history can stay unwitnessed for up to 24h. (The /internal/cron/anchor handler already loops Tick for a 25 s budget and checks the Bearer CRON_SECRET in constant time; keep that.) Use Supabase pg_cron + pg_net to call /internal/cron/anchor every 10 minutes with that header. Also schedule `ledgerctl verify` and the business-row re-hash nightly; today they exist only as a CLI. Alert if the newest ledger entry is unwitnessed for more than 60 min, and page on ErrConflict.

## 5. Proof bundle (per report version or source snapshot)
```json
{"v":1,
 "subject":{"kind":"report","id":"<uuid>","version":3,"file_sha256":"<hex>"},
 "payload":{ "...non-PII canonical business row, includes content_sha256..." },
 "entry":{"seq":1234,"recorded_at":"...","entity_type":"report","entity_id":"<uuid>","event":"issued",
          "payload_sha256":"<hex>","prev_hash":"<hex>","entry_hash":"<hex>"},
 "inclusion":{"leaf_index":233,"tree_size":500,"audit_path":["<hex>","..."]},
 "checkpoint":{"body":{"...as above..."},"hash":"<hex>","sig":{"alg":"ES256","key_id":"ck-2026-12","value":"<b64 DER>"}},
 "witnesses":[
   {"type":"rfc3161","tsa":"<CA name>","token_der_b64":"<b64 TimeStampResp>"},
   {"type":"evm","chain_id":8453,"contract":"0x...","tx_hash":"0x...","block_number":123}]}
```
Verification steps (CLI and public page do the same):
1. SHA-256(file) == payload.content_sha256 == subject.file_sha256.
2. SHA-256(JCS(payload)) == entry.payload_sha256.
3. Recompute entry_hash with the doc-03 encoding.
4. RFC 6962 inclusion: entry_hash at leaf_index of tree_size -> checkpoint.body.merkle_root.
5. SHA-256(JCS(checkpoint.body)) == checkpoint.hash; signature valid under the published key for key_id at issued_at.
6. TSA token: signature chains to the India PKI root (CCA), messageImprint == checkpoint.hash, genTime recorded.
7. anchoredAt(checkpoint.hash) != 0 on the named chain/contract via any public RPC; the Anchored event's submitter was the published submitter at that time.
The proof shows that this file existed, unchanged, by that time. Withdrawal or supersession is a later ledger event; current status comes from our status API, and the PDF must say so.

Privacy: only checkpoint hashes go on chain; leaf hashes and entries are never published. Proofs are given only to entitled users.

## 6. Keys and cost
- AWS KMS in ap-south-1, reached from Vercel by OIDC federation (no static AWS keys): ECC_NIST_P256 key for checkpoints, ECC_SECG_P256K1 key for the EVM submitter. Admin key on a hardware wallet held by Raghav. Interim before KMS is wired: env keys allowed only on Base Sepolia, never mainnet.
- Base: well under $0.01 per anchor in 2026; 10-minute cadence = at most ~4,400 anchors/month, so under $30 worst case, likely under $10. Keep ~$20 of ETH on Base; alert below $5.
- KMS: about $1 per key per month plus requests.
- Indian CA TSA: price on request.
