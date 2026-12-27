// Package published says which private keys everyone knows: those a developer's own chain starts with.
package published

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Phrase is the phrase the keys everyone knows are made from (BIP 39, no password), by Path with the account's number after it (BIP 32, BIP 44):
// anvil's (foundry crates/anvil/src/config.rs, DEFAULT_MNEMONIC) and hardhat's (hardhat-core
// src/internal/core/config/default-config.ts, HARDHAT_NETWORK_MNEMONIC). anvil starts with the first 10, hardhat with 20.
const (
	Phrase = "test test test test test test test test test test test junk"
	Path   = "m/44'/60'/0'/0/"
)

// digests are the SHA-256 digests of the first 20 private keys of Phrase, each as its 32 bytes. TestDigests makes them anew.
// Whoever reads the tools' documentation can sign with these keys, so what such an account owns on a chain others use is anyone's. No
// key stands here.
var digests = map[string]bool{
	"59891c96881dfbcf7d2ddc270b7813e666694fbbffe8ddd2736bf91c1b0e85d4": true,
	"bca4c2c0761d850f0c403a699280f70f86ab6659a611ada431019203cd66098f": true,
	"193ae84c4c9567c25105535802f463f3f8dc420b0ce9a5b57c7931c764e623d6": true,
	"e25a680eff8baac7b15129a830ecc40211017919d5d32fce8c6b409af753e50f": true,
	"6718ba8966161cc843e01e8d19f018859e1bcba7f0e8f2c108578b497ac408b7": true,
	"ac29b3735d1b57180dea890d6321cd27e593723cbe9e227eed8a3fa35945122c": true,
	"93e372c67f7238faf2dfdc029246b299e88d71937680cbb895fedeb2a262ed19": true,
	"59ad99d565557cc0968550ed2f5ea5ff5fd1d279324a25d324a531053c9c16a3": true,
	"2d1831e800ec18fe3e29da2e4357db936efce5b9792d76683d465582f0910db0": true,
	"25061aad2bb0917814989eb38f95608a744ecb8173fdce329486e8b83086e5f0": true,
	"ea72a3e7d4937af3e138d48889290ace71d6fa2c9846509efee3ff2483fbc8da": true,
	"e77b7f2257fe244cec79340345d2044069e5544129acce4947388e67a6b26200": true,
	"3d10abbc9c3e287bd2c89cd83cf1849b9368352fe9318823bb25cafd0aa23fbd": true,
	"6503803831c946cdadd00c0116828972f5dcdffa5f2417ea136f75eba8a58859": true,
	"74f97a55058da1bab0311ae9d2530606fd1aed2612b552886a4163a290633b63": true,
	"b8acf5d5eb4e7fd0b086cc02be9efbb57ced88c3528e151565341e685753cbee": true,
	"a9c85ef9ebbbe0685ca5c740e814b69797a557e0bdabd24e7363b2c72fa3f929": true,
	"c188a572f30c631c29864a510a25759a260e95a52df2f83b89c64436411a5de2": true,
	"ac70e04ef12b755b829661e0f57bd3349f0f006536b739f154212be4c1a7191f": true,
	"fd375fcf38ac71dd90e0ff16ae924cd13bd9dd120a8b6135b3e63b87b8ff532f": true,
}

// Known reports text that is one of the keys, with 0x or without, or the phrase itself.
func Known(text string) bool {
	if strings.Join(strings.Fields(text), " ") == Phrase {
		return true
	}
	text = strings.TrimSpace(text)
	if len(text) == 66 && (text[:2] == "0x" || text[:2] == "0X") {
		text = text[2:]
	}
	key, err := hex.DecodeString(text)
	if err != nil || len(key) != 32 {
		return false
	}
	d := sha256.Sum256(key)
	return digests[hex.EncodeToString(d[:])]
}
