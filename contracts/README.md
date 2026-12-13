# CheckpointAnchor

`CheckpointAnchor.sol` is the public-chain witness of ADR 0012 and anchoring
spec s3: a non-upgradeable contract (no proxy) that records the first block
timestamp at which each checkpoint hash was anchored.

- `admin` (immutable): a cold key on a hardware wallet. It can only rotate
  the submitter.
- `submitter`: the hot key that calls `anchor(bytes32)`. Production: an AWS
  KMS `ECC_SECG_P256K1` key (`EVM_KMS_KEY_ID`). Base Sepolia only: an
  environment key (`EVM_PRIVATE_KEY`); config refuses that on mainnet.
- `anchor(h)` is idempotent: a second call for the same hash returns without
  writing or emitting. There is deliberately no ordering rule on chain: a
  stolen hot key can only add hashes that never match a signed checkpoint;
  ordering and continuity are proven off chain by `prev_checkpoint_hash`.

## Build (pinned)

| Setting | Value |
|---|---|
| Compiler | solc **0.8.28** (`solc-static-linux` v0.8.28, sha256 `9a0fb7e0db2c0641dbae1c5cc645dc686820c83af516226abb1c0a2f76636f25`, matches the solc-bin list) |
| EVM version | `cancun` (supported on Base since Ecotone) |
| Optimizer | on, 200 runs |
| Metadata hash | `none` (so the bytecode is reproducible from source alone) |

```sh
solc --evm-version cancun --optimize --optimize-runs 200 --metadata-hash none \
     --abi --bin -o contracts/build --overwrite contracts/CheckpointAnchor.sol
go run github.com/ethereum/go-ethereum/cmd/abigen@v1.17.11 --v2 \
     --abi contracts/build/CheckpointAnchor.abi --bin contracts/build/CheckpointAnchor.bin \
     --pkg anchorcontract --type CheckpointAnchor \
     --out internal/chain/evm/anchorcontract/checkpoint_anchor.go
```

`contracts/build/` holds the ABI and bytecode the Go bindings were generated
from. The CI job `contracts` recompiles the source with the pinned solc and
fails if either differs, so the bindings can never drift from the source.

## Tests

The Go tests run the real bytecode on go-ethereum's simulated backend
(`internal/chain/evm`, `internal/integration`): first anchor, 10-block
confirmation, crash between signing and broadcast, idempotent re-anchor,
stuck-transaction replacement, nonce reservation, a key that is not the
submitter, and an RPC on the wrong chain.

Contract-level tests to add with Foundry before mainnet (CI job outline):

```yaml
contracts-foundry:
  runs-on: ubuntu-latest
  steps:
    - uses: actions/checkout@v4
    - uses: foundry-rs/foundry-toolchain@v1   # pin to a commit SHA
    - run: forge test --root contracts -vvv
```

with tests for: only `submitter` can anchor; only `admin` can rotate; a
rotated-out submitter is refused; `anchoredAt` is first-write-wins and a
repeat emits no event; `SubmitterChanged` carries previous and next.

## Deploy to Base Sepolia (chain 84532)

Prerequisites: Foundry (`forge`, `cast`), a funded deployer key on Base
Sepolia (faucet), the admin address (hardware wallet) and the submitter
address (for preview, the address of `EVM_PRIVATE_KEY`:
`cast wallet address --private-key $EVM_PRIVATE_KEY`).

```sh
export RPC=https://sepolia.base.org            # or a provider URL; keep keys out of shell history
export ADMIN=0x...                              # hardware wallet address
export SUBMITTER=0x...                          # hot key address

# Option A: forge, with source verification on Basescan
# (contracts/foundry.toml pins the compiler settings above)
forge create --root contracts CheckpointAnchor.sol:CheckpointAnchor \
  --rpc-url "$RPC" --interactive \
  --constructor-args "$ADMIN" "$SUBMITTER" \
  --verify --verifier etherscan --chain 84532 --etherscan-api-key "$BASESCAN_API_KEY" \
  --broadcast

# Option B: cast, from the committed bytecode
cast send --rpc-url "$RPC" --interactive --create \
  "$(cat contracts/build/CheckpointAnchor.bin)$(cast abi-encode 'constructor(address,address)' "$ADMIN" "$SUBMITTER" | cut -c3-)"

# Check it
cast call --rpc-url "$RPC" "$CONTRACT" 'submitter()(address)'
cast call --rpc-url "$RPC" "$CONTRACT" 'admin()(address)'
```

Then set, in the Vercel preview environment: `ANCHOR_WITNESSES=rfc3161,evm`,
`EVM_CHAIN_ID=84532`, `EVM_RPC_URL`, `EVM_CONTRACT=<address>`,
`EVM_START_BLOCK=<deployment block>`, `EVM_PRIVATE_KEY` (testnet only), and
fund the submitter with a little Sepolia ETH.

Mainnet (8453) is a launch gate: get the contract reviewed, deploy with the
admin on a hardware wallet, verify the source on Basescan, create the KMS
submitter key, and keep about $20 of ETH on the submitter (alert below $5).
