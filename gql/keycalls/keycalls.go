// Package keycalls is what Scrinia knows of library calls that take a secret key: which argument of which function is one.
// The GraphQL engine reads it to leave the value of a key out of its answers. It says nothing else of a call: whether a
// call is a source, a sink, a guard or a sanitizer is a judgement this module does not make, and asking the
// schema for one (Op.callRoles, ops(callRole:)) is refused with that reason. A program that has such a table gives
// its own (gql.NewCallRoleTable, gql.Config.CallRoles).
package keycalls

import (
	"fmt"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/registry"
)

// kind is the kind the engine masks the arguments of.
const kind = "secret_key"

// entry is a function that takes a key: its callee key as a call of the graph holds it, the arguments (0-based) that take the key and why.
type entry struct {
	callee string
	args   []int
	why    string
}

var entries = []entry{
	{"crypto/hmac.New", []int{1}, "keys a MAC with its second argument"},
	{"github.com/golang-jwt/jwt/v5.Token.SignedString", []int{0}, "signs the token with the key its argument holds"},
	{"github.com/golang-jwt/jwt/v5.SigningMethodHMAC.Sign", []int{1}, "computes an HMAC signature keyed by its second argument"},
	{"github.com/golang-jwt/jwt/v5.SigningMethodHMAC.Verify", []int{2}, "verifies an HMAC signature keyed by its third argument"},
	{"node:crypto.createHmac", []int{1}, "keys a MAC or a cipher with its second argument"},
	{"node:crypto.createCipheriv", []int{1}, "keys a MAC or a cipher with its second argument"},
	{"node:crypto.createDecipheriv", []int{1}, "keys a MAC or a cipher with its second argument"},
	{"node:crypto.createSecretKey", []int{0}, "makes a secret key object of its first argument"},
}

// Table is the table a reader is given (gql.Config.CallRoles): the calls that take a key, the options a program takes a
// secret by, the files package managers read settings from, and the versions libraries were read at. It is built once.
var Table = sync.OnceValues(func() (*gql.CallRoleTable, error) {
	var es []gql.CallRoleEntry
	for _, e := range entries {
		es = append(es, gql.CallRoleEntry{Key: e.callee, Role: "credential", Kind: kind, Args: e.args, Why: e.why})
	}
	t, err := gql.NewCallRoleTable(es, registry.CommandOptions(), libraries()...)
	if err != nil {
		return nil, fmt.Errorf("keycalls: %w", err)
	}
	files, manifests, later := registry.ManagerFiles()
	var since []gql.LaterSettings
	for _, l := range later {
		since = append(since, gql.LaterSettings(l))
	}
	readAt, err := registry.ReadAt()
	if err != nil {
		return nil, fmt.Errorf("keycalls: %w", err)
	}
	return t.WithManagerFiles(files, manifests, since).WithReadAt(readAt).KeysOnly(), nil
})

// libraries are the libraries whose functions sign for a script.
func libraries() []gql.KeyLibrary {
	of := func(file string, types []string, keys map[string][]int, others string) gql.KeyLibrary {
		return gql.KeyLibrary{Language: "Solidity", Runtime: "solidity:builtin.", Package: file, Types: types, Keys: keys, Others: functions(others)}
	}
	return []gql.KeyLibrary{
		of("forge-std/src/Vm.sol", []string{"Vm", "VmSafe"}, vmKeys, vmOtherNames),
		of("forge-std/src/StdCheats.sol", []string{"StdCheats", "StdCheatsSafe"}, map[string][]int{"deriveRememberKey": {0}}, cheatsOtherNames),
		of("forge-std/src/StdUtils.sol", []string{"StdUtils"}, map[string][]int{"boundPrivateKey": {0}}, utilsOtherNames),
	}
}

// vmKeys are the functions of forge-std's Vm with a parameter privateKey or mnemonic (src/Vm.sol at 1.17.0).
var vmKeys = map[string][]int{
	"addr": {0}, "broadcast": {0}, "createWallet": {0}, "deriveKey": {0}, "publicKeyEd25519": {0}, "publicKeyP256": {0},
	"rememberKey": {0}, "rememberKeys": {0}, "sign": {0}, "signAndAttachDelegation": {1}, "signCompact": {0}, "signDelegation": {1},
	"signEd25519": {2}, "signKeychain": {0}, "signKeychainAdmin": {0}, "signP256": {0}, "signWithNonceUnsafe": {0},
	"startBroadcast": {0},
}

// functions is the set of the names listed.
func functions(names string) map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Fields(names) {
		out[n] = true
	}
	return out
}

// cheatsOtherNames and utilsOtherNames are the other functions src/StdCheats.sol and src/StdUtils.sol declare at 1.17.0, those
// they keep to themselves among them: with the files in the checkout, their own calls are calls like any other.
const (
	cheatsOtherNames = `
assumeAddressIsNot assumeNoBlacklisted assumeNotBlacklisted assumeNotForgeAddress assumeNotPayable assumeNotPrecompile
assumeNotZeroAddress assumePayable assumeUnusedAddress changePrank deal dealERC1155 dealERC721 deployCode deployCodeTo
destroyAccount expectAndMockCall hoax isFork makeAccount makeAddr makeAddrAndKey rawToConvertedEIP1559Detail
rawToConvertedEIPTx1559 rawToConvertedEIPTx1559s rawToConvertedReceipt rawToConvertedReceiptLogs rawToConvertedReceipts
readEIP1559ScriptArtifact readReceipt readReceipts readTx1559 readTx1559s rewind skip startHoax
_bytesToUint _console2_log_StdCheats _isPayable _pureChainId _viewChainId
`
	utilsOtherNames = `
_bound bound bytesToUint computeCreate2Address computeCreateAddress getTokenBalances hashInitCode
_addressFromLast20Bytes _castLogPayloadViewToPure _console2_log_StdUtils _sendLogPayload _sendLogPayloadView
`
)

// vmOtherNames are the other functions Vm and VmSafe declare at 1.17.0. In neither list, so that what is given to them, or read by
// what they run, is not known: a function a later version adds; ffi, ffiBytes, ffiString, ffiUint and tryFfi, which run a program
// with the environment of the command; setEnv, which puts a value where any read and any such program finds it.
const vmOtherNames = `
accessList accesses activeFork allowCheatcodes assertApproxEqAbs assertApproxEqAbsDecimal assertApproxEqRel
assertApproxEqRelDecimal assertEq assertEqDecimal assertFalse assertGe assertGeDecimal assertGt assertGtDecimal
assertLe assertLeDecimal assertLt assertLtDecimal assertNotEq assertNotEqDecimal assertTrue assume
assumeImplicitApproval assumeNoRevert attachBlob attachDelegation blobBaseFee blobhashes bound breakpoint
broadcastRawTransaction chainId clearMockedCalls cloneAccount closeFile coinbase computeCreate2Address
computeCreateAddress contains cool coolSlot copyFile copyStorage createDir createEd25519Key createFork
createSelectFork currentFilePath deal deleteSnapshot deleteSnapshots deleteStateSnapshot deleteStateSnapshots
deployCode difficulty dumpState ecAddAffine ecAddProjective ecAffineToProjective ecMulAffine ecMulProjective
ecProjectiveToAffine eip712HashStruct eip712HashType eip712HashTypedData ensNamehash envAddress envBool envBytes
envBytes32 envExists envInt envOr envString envUint etch eth_getLogs eth_getProof executeTransaction exists expectCall
expectCallMinGas expectCreate expectCreate2 expectDelegateCall expectEmit expectEmitAnonymous
expectKeychainAdminVerified expectKeychainVerified expectLogoURIUpdated expectPartialRevert expectRevert
expectSafeMemory expectSafeMemoryCall expectTip20LogoURIUpdated fee
foundryVersionAtLeast foundryVersionCmp fromRlp fsMetadata getArtifactPathByCode getArtifactPathByDeployedCode
getBlobBaseFee getBlobhashes getBlockNumber getBlockTimestamp getBroadcast getBroadcasts getChain getChainId getCode
getDeployedCode getDeployment getDeployments getEvmVersion getFoundryVersion getLabel getMappingKeyAndParentOf
getMappingLength getMappingSlotAt getNonce getRawBlockHeader getRecordedLogs getRecordedLogsJson getSelectors
getSlotNumber getStateDiff getStateDiffJson getStorageAccesses getStorageSlots getWallets indexOf interceptInitcode
isContext isDir isFile isImplicitlyApproved isIsolateMode isPersistent keyExists keyExistsJson keyExistsToml label
lastCallGas lastFrameGas load loadAllocs makePersistent mockCall mockCallRevert mockCalls mockFunction noAccessList
parseAddress parseBool parseBytes parseBytes32 parseInt parseJson parseJsonAddress parseJsonAddressArray
parseJsonArrayLength parseJsonBool parseJsonBoolArray parseJsonBytes parseJsonBytes32 parseJsonBytes32Array
parseJsonBytesArray parseJsonInt parseJsonIntArray parseJsonKeys parseJsonString parseJsonStringArray parseJsonType
parseJsonTypeArray parseJsonUint parseJsonUintArray parseToml parseTomlAddress parseTomlAddressArray parseTomlBool
parseTomlBoolArray parseTomlBytes parseTomlBytes32 parseTomlBytes32Array parseTomlBytesArray parseTomlInt
parseTomlIntArray parseTomlKeys parseTomlString parseTomlStringArray parseTomlType parseTomlTypeArray parseTomlUint
parseTomlUintArray parseUint pauseGasMetering pauseTracing prank prevrandao projectRoot prompt promptAddress
promptSecret promptSecretUint promptUint randomAddress randomBool randomBytes randomBytes4 randomBytes8 randomInt
randomUint readCallers readDir readFile readFileBinary readLine readLink record recordLogs registerMappingSstoreHook
registerSloadHook registerSstoreHook removeDir removeFile replace resetGasMetering resetNonce resolveEnv
resumeGasMetering resumeTracing revertTo revertToAndDelete revertToState revertToStateAndDelete revokePersistent roll
rollFork rollSlot rpc rpcJson rpcUrl rpcUrlStructs rpcUrls selectFork serializeAddress serializeBool serializeBytes
serializeBytes32 serializeInt serializeJson serializeJsonType serializeString serializeUint serializeUintToHex
setArbitraryStorage setBlockhash setEvmVersion setLogoURI setNonce setNonceUnsafe setSeed setTip20LogoURI
shuffle skip sleep snapshot snapshotGasLastCall snapshotGasLastFrame snapshotState snapshotValue sort split
startDebugTraceRecording startMappingRecording startPrank startSnapshotGas startStateDiffRecording
stopAndReturnDebugTraceRecording stopAndReturnStateDiff stopBroadcast stopExpectSafeMemory stopMappingRecording
stopPrank stopRecord stopSnapshotGas store toBase64 toBase64URL toLowercase toRlp toString toUppercase transact trim
txGasPrice unixTime verifyEd25519 warmSlot warp writeFile writeFileBinary writeJson writeLine writeToml
`
