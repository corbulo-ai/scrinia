// Declarations of github.com/cosmos/cosmos-sdk/crypto/ledger at v0.53.8 (declarations only, no body).

package ledger

import (
	p2 "github.com/cosmos/cosmos-sdk/codec"
	p0 "github.com/cosmos/cosmos-sdk/crypto/hd"
	p1 "github.com/cosmos/cosmos-sdk/crypto/types"
)

const AppName = "Cosmos"

func NewPrivKeySecp256k1(path p0.BIP44Params, hrp string) (p1.LedgerPrivKey, string, error)
func NewPrivKeySecp256k1Unsafe(path p0.BIP44Params) (p1.LedgerPrivKeyAminoJSON, error)

type Options struct {
	discoverLedger    discoverLedgerFn
	createPubkey      createPubkeyFn
	appName           string
	skipDERConversion bool
}
type PrivKeyLedgerSecp256k1 struct {
	CachedPubKey p1.PubKey
	Path         p0.BIP44Params
}

func (PrivKeyLedgerSecp256k1) PubKey() p1.PubKey
func (PrivKeyLedgerSecp256k1) Sign(message []byte) ([]byte, error)
func (PrivKeyLedgerSecp256k1) SignLedgerAminoJSON(message []byte) ([]byte, error)
func (PrivKeyLedgerSecp256k1) ValidateKey() error
func (*PrivKeyLedgerSecp256k1) AssertIsPrivKeyInner()
func (PrivKeyLedgerSecp256k1) Bytes() []byte
func (PrivKeyLedgerSecp256k1) Equals(other p1.LedgerPrivKey) bool
func (PrivKeyLedgerSecp256k1) Type() string
func RegisterAmino(cdc *p2.LegacyAmino)

type SECP256K1 interface {
	Close() error
	GetAddressPubKeySECP256K1([]uint32, string) ([]byte, string, error)
	GetPublicKeySECP256K1([]uint32) ([]byte, error)
	SignSECP256K1([]uint32, []byte, byte) ([]byte, error)
}

func SetAppName(appName string)
func SetCreatePubkey(fn createPubkeyFn)
func SetDERConversion(enabled bool)
func SetDiscoverLedger(fn discoverLedgerFn)
func SetSkipDERConversion()
func ShowAddress(path p0.BIP44Params, expectedPubKey p1.PubKey, accountAddressPrefix string) error

type createPubkeyFn func([]byte) p1.PubKey
type discoverLedgerFn func() (SECP256K1, error)
