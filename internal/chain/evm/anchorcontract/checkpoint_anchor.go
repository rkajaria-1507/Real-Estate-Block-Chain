// Code generated via abigen V2 - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package anchorcontract

import (
	"bytes"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Reference imports to suppress errors if they are not otherwise used.
var (
	_ = bytes.Equal
	_ = errors.New
	_ = big.NewInt
	_ = common.Big1
	_ = types.BloomLookup
	_ = abi.ConvertType
)

// CheckpointAnchorMetaData contains all meta data concerning the CheckpointAnchor contract.
var CheckpointAnchorMetaData = bind.MetaData{
	ABI: "[{\"inputs\":[{\"internalType\":\"address\",\"name\":\"_admin\",\"type\":\"address\"},{\"internalType\":\"address\",\"name\":\"_submitter\",\"type\":\"address\"}],\"stateMutability\":\"nonpayable\",\"type\":\"constructor\"},{\"anonymous\":false,\"inputs\":[{\"indexed\":true,\"internalType\":\"bytes32\",\"name\":\"checkpointHash\",\"type\":\"bytes32\"},{\"indexed\":true,\"internalType\":\"address\",\"name\":\"submitter\",\"type\":\"address\"},{\"indexed\":false,\"internalType\":\"uint64\",\"name\":\"at\",\"type\":\"uint64\"}],\"name\":\"Anchored\",\"type\":\"event\"},{\"anonymous\":false,\"inputs\":[{\"indexed\":true,\"internalType\":\"address\",\"name\":\"previous\",\"type\":\"address\"},{\"indexed\":true,\"internalType\":\"address\",\"name\":\"next\",\"type\":\"address\"}],\"name\":\"SubmitterChanged\",\"type\":\"event\"},{\"inputs\":[],\"name\":\"admin\",\"outputs\":[{\"internalType\":\"address\",\"name\":\"\",\"type\":\"address\"}],\"stateMutability\":\"view\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"bytes32\",\"name\":\"h\",\"type\":\"bytes32\"}],\"name\":\"anchor\",\"outputs\":[],\"stateMutability\":\"nonpayable\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"bytes32\",\"name\":\"\",\"type\":\"bytes32\"}],\"name\":\"anchoredAt\",\"outputs\":[{\"internalType\":\"uint64\",\"name\":\"\",\"type\":\"uint64\"}],\"stateMutability\":\"view\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"next\",\"type\":\"address\"}],\"name\":\"setSubmitter\",\"outputs\":[],\"stateMutability\":\"nonpayable\",\"type\":\"function\"},{\"inputs\":[],\"name\":\"submitter\",\"outputs\":[{\"internalType\":\"address\",\"name\":\"\",\"type\":\"address\"}],\"stateMutability\":\"view\",\"type\":\"function\"}]",
	ID:  "CheckpointAnchor",
	Bin: "0x60a060405234801561000f575f5ffd5b506040516103ba3803806103ba83398101604081905261002e91610070565b6001600160a01b039182166080525f80546001600160a01b031916919092161790556100a1565b80516001600160a01b038116811461006b575f5ffd5b919050565b5f5f60408385031215610081575f5ffd5b61008a83610055565b915061009860208401610055565b90509250929050565b6080516102fb6100bf5f395f818160f7015261012401526102fb5ff3fe608060405234801561000f575f5ffd5b5060043610610055575f3560e01c80635a91f743146100595780638dc45d9a1461006e5780639591a6101461009d578063eecdf927146100df578063f851a440146100f2575b5f5ffd5b61006c6100673660046102aa565b610119565b005b5f54610080906001600160a01b031681565b6040516001600160a01b0390911681526020015b60405180910390f35b6100c66100ab3660046102d7565b60016020525f908152604090205467ffffffffffffffff1681565b60405167ffffffffffffffff9091168152602001610094565b61006c6100ed3660046102d7565b6101db565b6100807f000000000000000000000000000000000000000000000000000000000000000081565b336001600160a01b037f000000000000000000000000000000000000000000000000000000000000000016146101825760405162461bcd60e51b81526020600482015260096024820152683737ba1030b236b4b760b91b60448201526064015b60405180910390fd5b5f80546040516001600160a01b03808516939216917f0b58a643e259107d3f251effee8248c1dc89b4530c88dd514960273e8961e48191a35f80546001600160a01b0319166001600160a01b0392909216919091179055565b5f546001600160a01b031633146102245760405162461bcd60e51b815260206004820152600d60248201526c3737ba1039bab136b4ba3a32b960991b6044820152606401610179565b5f8181526001602052604090205467ffffffffffffffff16156102445750565b5f81815260016020908152604091829020805467ffffffffffffffff19164267ffffffffffffffff169081179091559151918252339183917f0733e5a0823eaea6686da77c223c685bd0c96ab61f1323c5ab21d5ecc786f53a910160405180910390a350565b5f602082840312156102ba575f5ffd5b81356001600160a01b03811681146102d0575f5ffd5b9392505050565b5f602082840312156102e7575f5ffd5b503591905056fea164736f6c634300081c000a",
}

// CheckpointAnchor is an auto generated Go binding around an Ethereum contract.
type CheckpointAnchor struct {
	abi abi.ABI
}

// GetABI returns the ABI associated with this contract binding.
func (c *CheckpointAnchor) GetABI() abi.ABI {
	return c.abi
}

// NewCheckpointAnchor creates a new instance of CheckpointAnchor.
func NewCheckpointAnchor() *CheckpointAnchor {
	parsed, err := CheckpointAnchorMetaData.ParseABI()
	if err != nil {
		panic(errors.New("invalid ABI: " + err.Error()))
	}
	return &CheckpointAnchor{abi: *parsed}
}

// Instance creates a wrapper for a deployed contract instance at the given address.
// Use this to create the instance object passed to abigen v2 library functions Call, Transact, etc.
func (c *CheckpointAnchor) Instance(backend bind.ContractBackend, addr common.Address) *bind.BoundContract {
	return bind.NewBoundContract(addr, c.abi, backend, backend, backend)
}

// PackConstructor is the Go binding used to pack the parameters required for
// contract deployment.
//
// Solidity: constructor(address _admin, address _submitter) returns()
func (checkpointAnchor *CheckpointAnchor) PackConstructor(_admin common.Address, _submitter common.Address) []byte {
	enc, err := checkpointAnchor.abi.Pack("", _admin, _submitter)
	if err != nil {
		panic(err)
	}
	return enc
}

// PackAdmin is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf851a440.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function admin() view returns(address)
func (checkpointAnchor *CheckpointAnchor) PackAdmin() []byte {
	enc, err := checkpointAnchor.abi.Pack("admin")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackAdmin is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xf851a440.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function admin() view returns(address)
func (checkpointAnchor *CheckpointAnchor) TryPackAdmin() ([]byte, error) {
	return checkpointAnchor.abi.Pack("admin")
}

// UnpackAdmin is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0xf851a440.
//
// Solidity: function admin() view returns(address)
func (checkpointAnchor *CheckpointAnchor) UnpackAdmin(data []byte) (common.Address, error) {
	out, err := checkpointAnchor.abi.Unpack("admin", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// PackAnchor is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xeecdf927.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function anchor(bytes32 h) returns()
func (checkpointAnchor *CheckpointAnchor) PackAnchor(h [32]byte) []byte {
	enc, err := checkpointAnchor.abi.Pack("anchor", h)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackAnchor is the Go binding used to pack the parameters required for calling
// the contract method with ID 0xeecdf927.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function anchor(bytes32 h) returns()
func (checkpointAnchor *CheckpointAnchor) TryPackAnchor(h [32]byte) ([]byte, error) {
	return checkpointAnchor.abi.Pack("anchor", h)
}

// PackAnchoredAt is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9591a610.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function anchoredAt(bytes32 ) view returns(uint64)
func (checkpointAnchor *CheckpointAnchor) PackAnchoredAt(arg0 [32]byte) []byte {
	enc, err := checkpointAnchor.abi.Pack("anchoredAt", arg0)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackAnchoredAt is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x9591a610.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function anchoredAt(bytes32 ) view returns(uint64)
func (checkpointAnchor *CheckpointAnchor) TryPackAnchoredAt(arg0 [32]byte) ([]byte, error) {
	return checkpointAnchor.abi.Pack("anchoredAt", arg0)
}

// UnpackAnchoredAt is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x9591a610.
//
// Solidity: function anchoredAt(bytes32 ) view returns(uint64)
func (checkpointAnchor *CheckpointAnchor) UnpackAnchoredAt(data []byte) (uint64, error) {
	out, err := checkpointAnchor.abi.Unpack("anchoredAt", data)
	if err != nil {
		return *new(uint64), err
	}
	out0 := *abi.ConvertType(out[0], new(uint64)).(*uint64)
	return out0, nil
}

// PackSetSubmitter is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5a91f743.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function setSubmitter(address next) returns()
func (checkpointAnchor *CheckpointAnchor) PackSetSubmitter(next common.Address) []byte {
	enc, err := checkpointAnchor.abi.Pack("setSubmitter", next)
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSetSubmitter is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x5a91f743.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function setSubmitter(address next) returns()
func (checkpointAnchor *CheckpointAnchor) TryPackSetSubmitter(next common.Address) ([]byte, error) {
	return checkpointAnchor.abi.Pack("setSubmitter", next)
}

// PackSubmitter is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x8dc45d9a.  This method will panic if any
// invalid/nil inputs are passed.
//
// Solidity: function submitter() view returns(address)
func (checkpointAnchor *CheckpointAnchor) PackSubmitter() []byte {
	enc, err := checkpointAnchor.abi.Pack("submitter")
	if err != nil {
		panic(err)
	}
	return enc
}

// TryPackSubmitter is the Go binding used to pack the parameters required for calling
// the contract method with ID 0x8dc45d9a.  This method will return an error
// if any inputs are invalid/nil.
//
// Solidity: function submitter() view returns(address)
func (checkpointAnchor *CheckpointAnchor) TryPackSubmitter() ([]byte, error) {
	return checkpointAnchor.abi.Pack("submitter")
}

// UnpackSubmitter is the Go binding that unpacks the parameters returned
// from invoking the contract method with ID 0x8dc45d9a.
//
// Solidity: function submitter() view returns(address)
func (checkpointAnchor *CheckpointAnchor) UnpackSubmitter(data []byte) (common.Address, error) {
	out, err := checkpointAnchor.abi.Unpack("submitter", data)
	if err != nil {
		return *new(common.Address), err
	}
	out0 := *abi.ConvertType(out[0], new(common.Address)).(*common.Address)
	return out0, nil
}

// CheckpointAnchorAnchored represents a Anchored event raised by the CheckpointAnchor contract.
type CheckpointAnchorAnchored struct {
	CheckpointHash [32]byte
	Submitter      common.Address
	At             uint64
	Raw            *types.Log // Blockchain specific contextual infos
}

const CheckpointAnchorAnchoredEventName = "Anchored"

// ContractEventName returns the user-defined event name.
func (CheckpointAnchorAnchored) ContractEventName() string {
	return CheckpointAnchorAnchoredEventName
}

// UnpackAnchoredEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event Anchored(bytes32 indexed checkpointHash, address indexed submitter, uint64 at)
func (checkpointAnchor *CheckpointAnchor) UnpackAnchoredEvent(log *types.Log) (*CheckpointAnchorAnchored, error) {
	event := "Anchored"
	if len(log.Topics) == 0 {
		return nil, bind.ErrNoEventSignature
	}
	if log.Topics[0] != checkpointAnchor.abi.Events[event].ID {
		return nil, bind.ErrEventSignatureMismatch
	}
	out := new(CheckpointAnchorAnchored)
	if len(log.Data) > 0 {
		if err := checkpointAnchor.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range checkpointAnchor.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}

// CheckpointAnchorSubmitterChanged represents a SubmitterChanged event raised by the CheckpointAnchor contract.
type CheckpointAnchorSubmitterChanged struct {
	Previous common.Address
	Next     common.Address
	Raw      *types.Log // Blockchain specific contextual infos
}

const CheckpointAnchorSubmitterChangedEventName = "SubmitterChanged"

// ContractEventName returns the user-defined event name.
func (CheckpointAnchorSubmitterChanged) ContractEventName() string {
	return CheckpointAnchorSubmitterChangedEventName
}

// UnpackSubmitterChangedEvent is the Go binding that unpacks the event data emitted
// by contract.
//
// Solidity: event SubmitterChanged(address indexed previous, address indexed next)
func (checkpointAnchor *CheckpointAnchor) UnpackSubmitterChangedEvent(log *types.Log) (*CheckpointAnchorSubmitterChanged, error) {
	event := "SubmitterChanged"
	if len(log.Topics) == 0 {
		return nil, bind.ErrNoEventSignature
	}
	if log.Topics[0] != checkpointAnchor.abi.Events[event].ID {
		return nil, bind.ErrEventSignatureMismatch
	}
	out := new(CheckpointAnchorSubmitterChanged)
	if len(log.Data) > 0 {
		if err := checkpointAnchor.abi.UnpackIntoInterface(out, event, log.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range checkpointAnchor.abi.Events[event].Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if err := abi.ParseTopics(out, indexed, log.Topics[1:]); err != nil {
		return nil, err
	}
	out.Raw = log
	return out, nil
}
