package registry

import (
	"crypto/sha256"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/datadoc"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/jsonfile"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// recordPaths are a path of each kind of record of deployed contracts, for which a rule reads the file.
var recordPaths = []string{
	"broadcast/Deploy.s.sol/1/run-latest.json",
	"broadcast/multi/Deploy.s.sol-1733944384/run.json",
	".openzeppelin/mainnet.json",
	"ignition/deployments/chain-1/journal.jsonl",
	"addresses.json",
	"deployments/op/Token.json", // read as the language that owns it hands it over (languageRecord)
}

// recordReader reads a record as the pipeline does: the format's reading, then the catalogue's rules.
func recordReader(t testing.TB) func(path string, content []byte) (*model.FileFragment, error) {
	t.Helper()
	f, err := jsonfile.New()
	require.NoError(t, err)
	cat, err := Catalogue()
	require.NoError(t, err)
	rules, _ := cat.Docs(f.Name())
	require.NotEmpty(t, rules)
	return func(path string, content []byte) (*model.FileFragment, error) {
		file := lang.File{Path: path, Size: int64(len(content)), Content: sha256.Sum256(content), Class: model.CodeClassConfig}
		df, err := f.Read(file, content)
		if err != nil {
			return nil, err
		}
		if path == recordPaths[5] {
			fb := model.NewFileBuilder(model.FileHeader{Lang: jsonfile.ID, Access: model.DeclaredAccessNone, Values: model.DeclaredValuesStated,
				Signatures: model.DeclaredSignaturesStated, Expansions: model.DeclaredExpansionsStated, Class: file.Class, Size: uint32(len(content)),
				Content: file.Content, Cond: model.NoCond}, []uint32{0})
			if err := datadoc.AddRecord(fb, file, uint32(len(content)), df, rules, func(string) (string, bool) { return "10\n", true }); err != nil {
				return nil, err
			}
			return fb.Finish()
		}
		return datadoc.Build(file, f.ID(), content, df, rules, nil, nil)
	}
}

const (
	oneAccount = "0xaAaAaAaaAaAaAaaAaAAAAAAAAaaaAaAaAaaAaaAa"
	ownerTopic = "0x8be0079c531659141344cd1fd0a4f28419497f9722a3daafe3b4186f6b6457e0"
)

// runRecord is a run's record of n contracts, each with two arguments and a receipt of one event.
func runRecord(n int) string {
	var txs, receipts []string
	for i := range n {
		at := fmt.Sprintf("0x%040x", i+1)
		txs = append(txs, fmt.Sprintf(`{"hash":"0x%x","transactionType":"CREATE","contractName":"Pool","contractAddress":"%s","arguments":["%s","3000"],"transaction":{"from":"%s"}}`,
			i, at, oneAccount, oneAccount))
		receipts = append(receipts, fmt.Sprintf(`{"transactionHash":"0x%x","status":"0x1","logs":[{"address":"%s","logIndex":"0x0","data":"0x","topics":["%s","0x%064x","0x%064x"]}]}`,
			i, at, ownerTopic, 0, 17))
	}
	return `{"chain":1,"commit":"abc1234","timestamp":1733944384,"transactions":[` + strings.Join(txs, ",") + `],"receipts":[` + strings.Join(receipts, ",") + `]}`
}

// upgradesFile is a file of the OpenZeppelin upgrades plugins with n proxies.
func upgradesFile(n int) string {
	var proxies []string
	for i := range n {
		proxies = append(proxies, fmt.Sprintf(`{"address":"0x%040x","txHash":"0x%x","kind":"uups"}`, i+1, i))
	}
	return `{"manifestVersion":"3.2","admin":{"address":"` + oneAccount + `"},"proxies":[` + strings.Join(proxies, ",") + `],"impls":{}}`
}

// journal is a Hardhat Ignition journal of n contracts, each with an argument past 2^53 and an event.
func journal(n int) string {
	lines := []string{"", `{"chainId":1,"type":"DEPLOYMENT_INITIALIZE"}`}
	for i := range n {
		at := fmt.Sprintf("0x%040x", i+1)
		lines = append(lines,
			fmt.Sprintf(`{"constructorArgs":[{"_kind":"bigint","value":"9007199254740993"}],"contractName":"Pool","from":"%s","futureId":"M#%d","type":"DEPLOYMENT_EXECUTION_STATE_INITIALIZE"}`, oneAccount, i),
			fmt.Sprintf(`{"futureId":"M#%d","hash":"0x%x","receipt":{"status":"SUCCESS","logs":[{"address":"%s","logIndex":0,"data":"0x","topics":["%s","0x%064x","0x%064x"]}]},"type":"TRANSACTION_CONFIRM"}`,
				i, i, at, ownerTopic, 0, 17),
			fmt.Sprintf(`{"futureId":"M#%d","result":{"address":"%s","type":"SUCCESS"},"type":"DEPLOYMENT_EXECUTION_STATE_COMPLETE"}`, i, at))
	}
	return strings.Join(lines, "\n")
}

// accountList is a project's list of n chains with two accounts each.
func accountList(n int) string {
	var chains []string
	for i := range n {
		chains = append(chains, fmt.Sprintf(`"%d":{"Token":{"address":"0x%040x"},"Vault":{"address":"0x%040x","proxy":true}}`, i+1, i, i+n))
	}
	return "{" + strings.Join(chains, ",") + "}"
}

// deployRecord is a hardhat-deploy record whose contract was made with n arguments.
func deployRecord(n int) string {
	args := make([]string, n)
	for i := range args {
		args[i] = `"7"`
	}
	return fmt.Sprintf(`{"address":%q,"abi":[],"receipt":{"from":%q,"contractAddress":%q,"transactionHash":"0x01","status":1,"logs":[{"address":%q,"logIndex":3,"data":"0x","topics":[%q,"0x%064x","0x%064x"]}]},"args":[%s]}`,
		oneAccount, oneAccount, oneAccount, oneAccount, ownerTopic, 0, 17, strings.Join(args, ","))
}

// FuzzRecords: whatever the bytes of a record, reading it is an error or a fragment, never a panic.
func FuzzRecords(f *testing.F) {
	read := recordReader(f)
	for i := range recordPaths {
		f.Add(uint8(i), []byte(runRecord(2)))
	}
	f.Add(uint8(2), []byte(upgradesFile(2)))
	f.Add(uint8(3), []byte(journal(2)))
	f.Add(uint8(4), []byte(accountList(2)))
	f.Add(uint8(5), []byte(deployRecord(2)))
	f.Add(uint8(1), []byte(`{"deployments":[`+runRecord(1)+`,null,{}]}`))
	f.Add(uint8(0), []byte(`{"chain":1,"transactions":[{"transactionType":"CREATE","contractAddress":null}],"receipts":null}`))
	f.Fuzz(func(t *testing.T, which uint8, content []byte) {
		path := recordPaths[int(which)%len(recordPaths)]
		if frag, err := read(path, content); err == nil && frag == nil {
			t.Fatal("neither a fragment nor an error")
		}
	})
}

// allocated is the bytes work allocates.
func allocated(work func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	work()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// growsWithFile: four times the contracts make four times the rows and about four times the work. Bytes allocated stand for
// the work: twice too much is still in the band, growth with the square (sixteen times) is not.
func growsWithFile(t *testing.T, path string, record func(n int) string, rowsPer int) {
	t.Helper()
	read := recordReader(t)
	const n = 2500
	rows := func(k int) (entries int, bytes uint64) {
		content := []byte(record(k))
		bytes = allocated(func() {
			frag, err := read(path, content)
			require.NoError(t, err)
			entries = len(frag.Data.Role)
		})
		return entries, bytes
	}
	small, smallBytes := rows(n)
	large, largeBytes := rows(4 * n)
	require.Equal(t, 3*n*rowsPer, large-small)
	require.Less(t, float64(largeBytes)/float64(smallBytes), 8.0, "%d bytes for %d contracts, %d for %d", smallBytes, n, largeBytes, 4*n)
}

// TestRecordsGrowWithTheFile is not parallel: it reads the process's allocation.
func TestRecordsGrowWithTheFile(t *testing.T) {
	// per contract: its address, hash, sender, outcome, two arguments and the event
	growsWithFile(t, recordPaths[0], runRecord, 7)
	growsWithFile(t, recordPaths[2], upgradesFile, 3) // address, hash, kind
	growsWithFile(t, recordPaths[4], accountList, 4)  // two accounts, each its address and name
	growsWithFile(t, recordPaths[5], deployRecord, 1) // an argument
	growsWithFile(t, recordPaths[3], journal, 6)      // address, sender, hash, outcome, argument, event
}

// TestOddRecords: records that are valid and odd. A number past 2^53 is its digits; a chain's id is the same written as text;
// an account is one account however its digits are cased, and shown as recorded; a document nested deep is read.
func TestOddRecords(t *testing.T) {
	t.Parallel()
	read := recordReader(t)
	entry := func(frag *model.FileFragment, role model.KeyRole) (key, value string) {
		for i, r := range frag.Data.Role {
			if r == role {
				return frag.Strings.At(frag.Data.Key[i]), frag.Strings.At(frag.Lits.Text[frag.Data.Lit[i]])
			}
		}
		t.Fatalf("no entry %s", role)
		return "", ""
	}
	nested := strings.Repeat("[", 5000) + strings.Repeat("]", 5000)
	for _, chain := range []string{`10`, `"10"`} {
		frag, err := read(recordPaths[0], []byte(fmt.Sprintf(`{"libraries":%s,"chain":%s,"transactions":[{"transactionType":"CREATE","contractAddress":%q,"arguments":["1",9007199254740993]}]}`,
			nested, chain, oneAccount)))
		require.NoError(t, err)
		key, value := entry(frag, model.KeyDeployedAddress)
		require.Equal(t, "10/"+strings.ToLower(oneAccount), key)
		require.Equal(t, oneAccount, value)
		last := ""
		for i, r := range frag.Data.Role {
			if r == model.KeyDeployedArgument {
				last = frag.Strings.At(frag.Lits.Text[frag.Data.Lit[i]])
			}
		}
		require.Equal(t, "9007199254740993", last)
	}
	// the upgrades plugins read their file with JSON.parse: of a member stated twice the last is the one
	frag, err := read(recordPaths[2], []byte(fmt.Sprintf(`{"proxies":[{"address":"0x00","kind":"uups","address":%q,"txHash":"0x01"}]}`, oneAccount)))
	require.NoError(t, err)
	_, value := entry(frag, model.KeyDeployedAddress)
	require.Equal(t, oneAccount, value)
	// a list of accounts is loaded by a JavaScript runtime, which skips a byte order mark, and one nested past any list is refused
	frag, err = read(recordPaths[4], []byte("\ufeff"+accountList(1)))
	require.NoError(t, err)
	key, _ := entry(frag, model.KeyDeployedAddress)
	require.Equal(t, "1/0x"+strings.Repeat("0", 40), key)
	_, err = read(recordPaths[4], []byte(`{"1":`+strings.Repeat(`{"a":`, 5000)+`1`+strings.Repeat("}", 5001)))
	require.ErrorContains(t, err, "nests deeper than 64")
	// foundry reads its records with serde_json, which refuses a member stated twice and a byte order mark: so does the index,
	// naming the line, and the file is a failed one, not one with no contract
	_, err = read(recordPaths[0], []byte("{\"chain\":1,\n\"chain\":10,\"transactions\":[]}"))
	require.ErrorContains(t, err, "line 2: the key chain is stated twice")
	_, err = read(recordPaths[0], []byte("\ufeff"+runRecord(1)))
	require.ErrorContains(t, err, "line 1")
	_, err = read(recordPaths[0], []byte(strings.Repeat("[", 20000)))
	require.Error(t, err)
}
