# Anchoring on a real Fabric network

Fabric is **not on the launch path** (ADR 0012): production witnesses each
signed checkpoint with RFC 3161 and Base. The adapter stays for a later
consortium, when a second organisation runs a peer. Fabric then becomes an
additional witness of the same checkpoints:

> Status: the chaincode's rules are unit-tested (`make chaincode-test`) and the
> Gateway client compiles against fabric-gateway v1.13, but this end-to-end
> path has **not yet been run against a live network**. Treat the steps below
> as the plan for that first run.

1. Start the Fabric test network from
   [fabric-samples](https://github.com/hyperledger/fabric-samples) with a
   channel named `wb-records`:

   ```sh
   cd fabric-samples/test-network
   ./network.sh up createChannel -c wb-records -ca
   ```

2. Deploy the chaincode from this repository:

   ```sh
   ./network.sh deployCC -c wb-records -ccn recordanchor \
     -ccp /path/to/Real-Estate-Block-Chain/chaincode/recordanchor -ccl go
   ```

3. Point the worker at Org1's gateway peer (paths are inside the test network's
   `organizations/` folder):

   ```sh
   ANCHOR_WITNESSES=fabric          # or rfc3161,evm,fabric
   FABRIC_PEER_ENDPOINT=localhost:7051
   FABRIC_GATEWAY_PEER=peer0.org1.example.com
   FABRIC_TLS_CERT=.../peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt
   FABRIC_MSP_ID=Org1MSP
   FABRIC_CERT=.../users/User1@org1.example.com/msp/signcerts/cert.pem
   FABRIC_KEY=.../users/User1@org1.example.com/msp/keystore/<the key file>
   FABRIC_CHANNEL=wb-records
   FABRIC_CHAINCODE=recordanchor
   ```

4. Check a batch from the peer CLI:

   ```sh
   peer chaincode query -C wb-records -n recordanchor -c '{"Args":["GetHead","WB"]}'
   ```

Switching from `simulated` to `fabric` on an existing database starts Fabric
anchoring from entry 1, because anchors are tracked per method. That is
intended: the simulated anchors are not evidence of anything.

Production topology (doc 03 s2.2) needs a second organisation running a peer
before the chain proves more than our own database does.
