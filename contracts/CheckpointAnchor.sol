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
