// Declarations of github.com/cosmos/cosmos-sdk/x/auth/signing at v0.53.8 (declarations only, no body).

package signing

import (
	p2 "context"
	p0 "cosmossdk.io/api/cosmos/tx/signing/v1beta1"
	p3 "cosmossdk.io/x/tx/signing"
	p5 "github.com/cosmos/cosmos-sdk/crypto/types"
	p4 "github.com/cosmos/cosmos-sdk/types"
	p1 "github.com/cosmos/cosmos-sdk/types/tx/signing"
)

func APISignModeToInternal(mode p0.SignMode) (p1.SignMode, error)
func APISignModesToInternal(modes []p0.SignMode) ([]p1.SignMode, error)
func GetSignBytesAdapter(ctx p2.Context, handlerMap *p3.HandlerMap, mode p1.SignMode, signerData SignerData, tx p4.Tx) ([]byte, error)
func NewSignModeHandlerMap(defaultMode p1.SignMode, handlers []SignModeHandler) SignModeHandlerMap

type SigVerifiableTx interface {
	GetPubKeys() ([]p5.PubKey, error)
	GetSignaturesV2() ([]p1.SignatureV2, error)
	GetSigners() ([][]byte, error)
	p4.Tx
}
type SignModeHandler interface {
	DefaultMode() p1.SignMode
	GetSignBytes(mode p1.SignMode, data SignerData, tx p4.Tx) ([]byte, error)
	Modes() []p1.SignMode
}
type SignModeHandlerMap struct {
	defaultMode      p1.SignMode
	modes            []p1.SignMode
	signModeHandlers map[p1.SignMode]SignModeHandler
}

func (SignModeHandlerMap) DefaultMode() p1.SignMode
func (SignModeHandlerMap) Modes() []p1.SignMode
func (SignModeHandlerMap) GetSignBytes(mode p1.SignMode, data SignerData, tx p4.Tx) ([]byte, error)
func (SignModeHandlerMap) GetSignBytesWithContext(ctx p2.Context, mode p1.SignMode, data SignerData, tx p4.Tx) ([]byte, error)

type SignModeHandlerWithContext interface {
	GetSignBytesWithContext(ctx p2.Context, mode p1.SignMode, data SignerData, tx p4.Tx) ([]byte, error)
	SignModeHandler
}
type SignerData struct {
	Address       string
	ChainID       string
	AccountNumber uint64
	Sequence      uint64
	PubKey        p5.PubKey
}
type Tx interface {
	SigVerifiableTx
	p4.TxWithMemo
	p4.FeeTx
	p4.TxWithTimeoutHeight
	p4.TxWithUnordered
	p4.HasValidateBasic
}
type V2AdaptableTx interface{ GetSigningTxData() p3.TxData }

func VerifySignature(ctx p2.Context, pubKey p5.PubKey, signerData p3.SignerData, signatureData p1.SignatureData, handler *p3.HandlerMap, txData p3.TxData) error
