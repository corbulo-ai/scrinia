// Declarations of github.com/golang-jwt/jwt/v5 at v5.3.1 (declarations only, no body).

package jwt

import (
	p2 "crypto"
	p1 "crypto/ecdsa"
	p3 "crypto/rsa"
	p0 "time"
)

type ClaimStrings []string

func (*ClaimStrings) UnmarshalJSON(data []byte) (err error)
func (ClaimStrings) MarshalJSON() (b []byte, err error)

type Claims interface {
	GetAudience() (ClaimStrings, error)
	GetExpirationTime() (*NumericDate, error)
	GetIssuedAt() (*NumericDate, error)
	GetIssuer() (string, error)
	GetNotBefore() (*NumericDate, error)
	GetSubject() (string, error)
}
type ClaimsValidator interface {
	Validate() error
	Claims
}

var ErrECDSAVerification error
var ErrEd25519Verification error
var ErrHashUnavailable error
var ErrInvalidKey error
var ErrInvalidKeyType error
var ErrInvalidType error
var ErrKeyMustBePEMEncoded error
var ErrNotECPrivateKey error
var ErrNotECPublicKey error
var ErrNotEdPrivateKey error
var ErrNotEdPublicKey error
var ErrNotRSAPrivateKey error
var ErrNotRSAPublicKey error
var ErrSignatureInvalid error
var ErrTokenExpired error
var ErrTokenInvalidAudience error
var ErrTokenInvalidClaims error
var ErrTokenInvalidId error
var ErrTokenInvalidIssuer error
var ErrTokenInvalidSubject error
var ErrTokenMalformed error
var ErrTokenNotValidYet error
var ErrTokenRequiredClaimMissing error
var ErrTokenSignatureInvalid error
var ErrTokenUnverifiable error
var ErrTokenUsedBeforeIssued error

func GetAlgorithms() (algs []string)
func GetSigningMethod(alg string) (method SigningMethod)

type Keyfunc func(*Token) (any, error)
type MapClaims map[string]any

func (MapClaims) GetExpirationTime() (*NumericDate, error)
func (MapClaims) GetNotBefore() (*NumericDate, error)
func (MapClaims) GetIssuedAt() (*NumericDate, error)
func (MapClaims) GetAudience() (ClaimStrings, error)
func (MapClaims) GetIssuer() (string, error)
func (MapClaims) GetSubject() (string, error)
func (MapClaims) parseNumericDate(key string) (*NumericDate, error)
func (MapClaims) parseClaimsString(key string) (ClaimStrings, error)
func (MapClaims) parseString(key string) (string, error)

var MarshalSingleStringAsArray bool

func New(method SigningMethod, opts ...TokenOption) *Token
func NewNumericDate(t p0.Time) *NumericDate
func NewParser(options ...ParserOption) *Parser
func NewValidator(opts ...ParserOption) *Validator
func NewWithClaims(method SigningMethod, claims Claims, opts ...TokenOption) *Token

var NoneSignatureTypeDisallowedError error

type NumericDate struct{ p0.Time }

func (NumericDate) MarshalJSON() (b []byte, err error)
func (*NumericDate) UnmarshalJSON(b []byte) (err error)
func Parse(tokenString string, keyFunc Keyfunc, options ...ParserOption) (*Token, error)
func ParseECPrivateKeyFromPEM(key []byte) (*p1.PrivateKey, error)
func ParseECPublicKeyFromPEM(key []byte) (*p1.PublicKey, error)
func ParseEdPrivateKeyFromPEM(key []byte) (p2.PrivateKey, error)
func ParseEdPublicKeyFromPEM(key []byte) (p2.PublicKey, error)
func ParseRSAPrivateKeyFromPEM(key []byte) (*p3.PrivateKey, error)
func ParseRSAPrivateKeyFromPEMWithPassword(key []byte, password string) (*p3.PrivateKey, error)
func ParseRSAPublicKeyFromPEM(key []byte) (*p3.PublicKey, error)
func ParseWithClaims(tokenString string, claims Claims, keyFunc Keyfunc, options ...ParserOption) (*Token, error)

type Parser struct {
	validMethods         []string
	useJSONNumber        bool
	skipClaimsValidation bool
	validator            *Validator
	decodeStrict         bool
	decodePaddingAllowed bool
}

func (*Parser) Parse(tokenString string, keyFunc Keyfunc) (*Token, error)
func (*Parser) ParseWithClaims(tokenString string, claims Claims, keyFunc Keyfunc) (*Token, error)
func (*Parser) ParseUnverified(tokenString string, claims Claims) (token *Token, parts []string, err error)
func (*Parser) DecodeSegment(seg string) ([]byte, error)

type ParserOption func(*Parser)

func RegisterSigningMethod(alg string, f func() SigningMethod)

type RegisteredClaims struct {
	Issuer    string       "json:\"iss,omitempty\""
	Subject   string       "json:\"sub,omitempty\""
	Audience  ClaimStrings "json:\"aud,omitempty\""
	ExpiresAt *NumericDate "json:\"exp,omitempty\""
	NotBefore *NumericDate "json:\"nbf,omitempty\""
	IssuedAt  *NumericDate "json:\"iat,omitempty\""
	ID        string       "json:\"jti,omitempty\""
}

func (RegisteredClaims) GetExpirationTime() (*NumericDate, error)
func (RegisteredClaims) GetNotBefore() (*NumericDate, error)
func (RegisteredClaims) GetIssuedAt() (*NumericDate, error)
func (RegisteredClaims) GetAudience() (ClaimStrings, error)
func (RegisteredClaims) GetIssuer() (string, error)
func (RegisteredClaims) GetSubject() (string, error)

type SigningMethod interface {
	Alg() string
	Sign(signingString string, key any) ([]byte, error)
	Verify(signingString string, sig []byte, key any) error
}
type SigningMethodECDSA struct {
	Name      string
	Hash      p2.Hash
	KeySize   int
	CurveBits int
}

func (*SigningMethodECDSA) Alg() string
func (*SigningMethodECDSA) Verify(signingString string, sig []byte, key any) error
func (*SigningMethodECDSA) Sign(signingString string, key any) ([]byte, error)

var SigningMethodES256 *SigningMethodECDSA
var SigningMethodES384 *SigningMethodECDSA
var SigningMethodES512 *SigningMethodECDSA

type SigningMethodEd25519 struct{}

func (*SigningMethodEd25519) Alg() string
func (*SigningMethodEd25519) Verify(signingString string, sig []byte, key any) error
func (*SigningMethodEd25519) Sign(signingString string, key any) ([]byte, error)

var SigningMethodEdDSA *SigningMethodEd25519

type SigningMethodHMAC struct {
	Name string
	Hash p2.Hash
}

func (*SigningMethodHMAC) Alg() string
func (*SigningMethodHMAC) Verify(signingString string, sig []byte, key any) error
func (*SigningMethodHMAC) Sign(signingString string, key any) ([]byte, error)

var SigningMethodHS256 *SigningMethodHMAC
var SigningMethodHS384 *SigningMethodHMAC
var SigningMethodHS512 *SigningMethodHMAC
var SigningMethodNone *signingMethodNone
var SigningMethodPS256 *SigningMethodRSAPSS
var SigningMethodPS384 *SigningMethodRSAPSS
var SigningMethodPS512 *SigningMethodRSAPSS
var SigningMethodRS256 *SigningMethodRSA
var SigningMethodRS384 *SigningMethodRSA
var SigningMethodRS512 *SigningMethodRSA

type SigningMethodRSA struct {
	Name string
	Hash p2.Hash
}

func (*SigningMethodRSA) Alg() string
func (*SigningMethodRSA) Verify(signingString string, sig []byte, key any) error
func (*SigningMethodRSA) Sign(signingString string, key any) ([]byte, error)

type SigningMethodRSAPSS struct {
	*SigningMethodRSA
	Options       *p3.PSSOptions
	VerifyOptions *p3.PSSOptions
}

func (*SigningMethodRSAPSS) Verify(signingString string, sig []byte, key any) error
func (*SigningMethodRSAPSS) Sign(signingString string, key any) ([]byte, error)

var TimePrecision p0.Duration

type Token struct {
	Raw       string
	Method    SigningMethod
	Header    map[string]any
	Claims    Claims
	Signature []byte
	Valid     bool
}

func (*Token) SignedString(key any) (string, error)
func (*Token) SigningString() (string, error)
func (*Token) EncodeSegment(seg []byte) string

type TokenOption func(*Token)

const UnsafeAllowNoneSignatureType unsafeNoneMagicConstant = "none signing method allowed"

type Validator struct {
	leeway       p0.Duration
	timeFunc     func() p0.Time
	requireExp   bool
	requireNbf   bool
	verifyIat    bool
	expectedAud  []string
	expectAllAud bool
	expectedIss  string
	expectedSub  string
}

func (*Validator) Validate(claims Claims) error
func (*Validator) verifyExpiresAt(claims Claims, cmp p0.Time, required bool) error
func (*Validator) verifyIssuedAt(claims Claims, cmp p0.Time, required bool) error
func (*Validator) verifyNotBefore(claims Claims, cmp p0.Time, required bool) error
func (*Validator) verifyAudience(claims Claims, cmp []string, expectAllAud bool) error
func (*Validator) verifyIssuer(claims Claims, cmp string, required bool) error
func (*Validator) verifySubject(claims Claims, cmp string, required bool) error

type VerificationKey interface{ p2.PublicKey | []uint8 }
type VerificationKeySet struct{ Keys []VerificationKey }

func WithAllAudiences(aud ...string) ParserOption
func WithAudience(aud ...string) ParserOption
func WithExpirationRequired() ParserOption
func WithIssuedAt() ParserOption
func WithIssuer(iss string) ParserOption
func WithJSONNumber() ParserOption
func WithLeeway(leeway p0.Duration) ParserOption
func WithNotBeforeRequired() ParserOption
func WithPaddingAllowed() ParserOption
func WithStrictDecoding() ParserOption
func WithSubject(sub string) ParserOption
func WithTimeFunc(f func() p0.Time) ParserOption
func WithValidMethods(methods []string) ParserOption
func WithoutClaimsValidation() ParserOption

type signingMethodNone struct{}

func (*signingMethodNone) Alg() string
func (*signingMethodNone) Verify(signingString string, sig []byte, key any) (err error)
func (*signingMethodNone) Sign(signingString string, key any) ([]byte, error)

type unsafeNoneMagicConstant string
