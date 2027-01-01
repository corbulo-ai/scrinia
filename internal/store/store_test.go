package store

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// sampleBody is a small valid body: a parameter returned.
func sampleBody(t testing.TB) *model.Body {
	b := model.NewBodyBuilder()
	b.StartBlock(b.NewBlock())
	l := b.AddLocal(b.String("x"), b.AddType(model.TypeSpec{Kind: model.TypeBasic, Basic: model.BasicInt, Elem: model.NoType,
		Key: model.NoType, Sym: model.NoSym, Len: -1}), model.LocalParam, 0, model.Site{Start: 1, End: 2})
	v := b.Param(model.OpHead{Prov: model.Prov(model.BasisTyped, model.CompletenessExact), Type: 0}, model.ParamPositional, l, 0)
	b.Return(model.Site{}, model.Prov(model.BasisTyped, model.CompletenessExact), v)
	body, err := b.Finish()
	require.NoError(t, err)
	return body
}

func sampleBlob(t testing.TB) []byte {
	bld := NewBuilder(KindBody, NewStamps(1))
	require.NoError(t, bld.Add(SecBody, 0, 0, sampleBody(t)))
	require.NoError(t, bld.Add(SecBody, 0, 1, sampleBody(t)))
	out, err := bld.Bytes()
	require.NoError(t, err)
	return out
}

func TestSectionRoundTrip(t *testing.T) {
	data := sampleBlob(t)
	b, err := Parse(data)
	require.NoError(t, err)
	require.Len(t, b.Entries(), 2)
	var got model.Body
	require.NoError(t, b.View(1, SecBody, &got))
	want := sampleBody(t)
	require.Equal(t, want.Ops.Kind, got.Ops.Kind)
	require.Equal(t, want.Locals.Site, got.Locals.Site)
	require.Equal(t, want.Strings.At(0), got.Strings.At(0))
	require.NoError(t, model.Validate(&got))
}

// Every column element of every stored layout has no padding and no pointers: a view reinterprets bytes as
// elements (ruling 5). Building the plans checks it; this names the types.
func TestStoredElementsHaveNoPaddingOrPointers(t *testing.T) {
	for _, st := range storedSets {
		p, err := planOf(st)
		require.NoError(t, err, st.String())
		for _, l := range p.leaves {
			if l.col {
				require.NoError(t, checkElement(l.typ), l.name)
			}
		}
	}
	type padded struct {
		A uint8
		B uint32
	}
	require.Error(t, checkElement(reflect.TypeOf(padded{})))
	require.Error(t, checkElement(reflect.TypeOf((*int)(nil))))
}

// recordedLayout is the LayoutHash FormatVersion was released with.
var recordedLayout = map[int]string{
	1:   "f2bc7380d9917791f563283d3e6791e3bc6963bc87de6cfc388f6c2f672ae743",
	2:   "62f79243e874944cdba3ccddfe89f39c76ccd8db0f645c1f4e5eaaa84b08296e",
	3:   "1b9650f738a7ff2c8028b2e0a898f5071dd119a2a38b98651f241bb86b4abef0",
	4:   "eb5307656b5029c156c16f66b9561a15f153460feb0299f1966a00bf481ed042",
	5:   "e6fe651defbf8ca56f9b82812d8e8eb63664ce754afa5a202b6c9eff3650f369",
	6:   "1c1573752f1e1d121a90d5450cc4bd0d7b02c07f499000ded3bd6bf5b1ff1866",
	7:   "bfe10ec51e983f2c4703c46a00bc098d1093ee8a4d0fd643dba8cc17c3d4f0a5",
	8:   "232eed77851aeaf393e9dab8a84793fba313d9ee05a51e7df32da617d0280a3f",
	9:   "b74323b215c43568974b785379f4c19648e4ad0c51a4dc8f370ac42a28dd2010",
	10:  "c4551600c7b675af2299e2bbf72b8f010202eb89be0a8c256cd7bc9cdf078707",
	11:  "58224be5b49268b23406bc378920c36ca7341f653f241441a45144e4292c46da",
	12:  "bc475f4bb3c54cde6c2348e138ad3c1f3cfd51536ae34274e985e8cfb4faecac",
	13:  "68ff4f2df0d09fa4e1d02696f3198d793a720b5fe2f18081301885498771fb14",
	14:  "9e3c88e5e2424249d27b384eac93229f3818e219d8ee3b78c66ba28b5f9b66b9",
	15:  "4c0b0d48cb646a205663c8cd25a8841e2b0dc3eb0d3ac22f31fd0a1e98c03a40",
	16:  "d57141f6222854d90bcdebc4256cfb227e1c1bfa72c8e3e62b2d1761fca7d418",
	17:  "2fa9d9c6a360a90454ed5c8f860355c9014ae6ee9f5121bc3740a53eb8c06d38",
	18:  "21ccc81c505e178729fdd870d3bbd0839e2e4014f8792ae453ef398211eae7aa",
	19:  "2d34ca42fee5272f3f29b03f18c2b381a823c6bf9e4120344fe26894526e5999",
	20:  "3a38d1063154509dbe59781bee9e0dbf9064a8f84a75ca306e621c9f7ba56a84",
	21:  "917cf7c2c44d38c46e0d8611c32c915df6a42b53638e4a9d4247410cdef57700",
	22:  "ac47e6d0805fba0dfea17f2d7334c662e47be1c51fb4e9ec214106640ba453db",
	23:  "b5507ffb4cf926a143ce9e091bb44b181fb85000fe86846de5ae36d7a719e154",
	24:  "015d55ab66eb408b5e5538ace9d865eb027dbfc15c64d2a0dd833440ddd31418",
	25:  "6998be4d3ab3e9fbc77402fbe450a62d9634eb5f86cf434c216801140331cc89",
	26:  "acebca6311a222c6f845748dca3930c00ec8163d1e825846b749f402867d42f8",
	27:  "b6f0674b5856d4c9ba7b6668e3d088cfa02aad6f3ee3decda9a356f1d4015798",
	28:  "525aacc7bc19f6fd25fb6329b4f3e2f55dff4de1453ce30a89935c5e324a4ebe",
	29:  "38ae6a54456afacc097587544addae60f082ee8a40e4b9f484a8f9de5ac7e917",
	30:  "a40a43b40e171cf13b02efe79dd3972698408dc3073d0f4262d7702616719df1",
	31:  "109f26c258a39d46ddafd2c4c8117dac3c6b4eb8e5c8e8f166c2417e754cb4d5",
	32:  "7e1c241af36e16b7be00500e6ba6c3d7858aa63b383d780875c12633d4154cfc",
	33:  "2e670b5721edbbf5b55192d8181c54df7622201b66ee6f7fd4e4baf42c2190cf",
	34:  "4d33bb024455f9f9f0e6ce119525da2836b1a778e78e369b7888cae55f227aa4",
	35:  "0e04e1e94380a9e18a60e930f240cff2c054ef2890c23efd6b9b57912eaae780",
	36:  "3db32bc2fab106063e8dc340b81c4f83d36e61564c48b50ed6bcdffb2ee91beb",
	37:  "7a85b41e3fe64612c203d0779d7457b6c31854dc2c15c09e9b92e517ad9b03e2",
	38:  "2f4a659315832a7a7417238d53cc3662b73d3a9210672f9bc858a4333abdb95e",
	39:  "ac0d0487376e904e0515b036c8433818df7ece502e691e0f51612885289f1624",
	40:  "282556f03aaf5141185058060b711593c9aded7564df1a35d8bda9828412d356",
	41:  "0463f31ea6cc80638c07f5e91304fc3bc21952cbeb7a952e7a69bddab9b45246",
	42:  "96e698058df8255d775b58739d5d1aa2719c3e8b1b6054b0fee3bb08ccf4befd",
	43:  "88d0a5eb75d19c74570d97aec3ab2cd19acbd78b80bd5a11c7b5487ff35d9418",
	44:  "3b34d57272a2feba13c801933255cea7025dfb5af7f5f7f6e23c30e5d1959a7e",
	45:  "55a8064231087e7d919e788b11f2044363ec68b9559cf18713c2f08fcabf93f0",
	46:  "6bc8954013786eba14eb372ee3e62109814155eb9c09d2e86a92a36ea70438f3",
	47:  "d338d1bad2016afbc7d3f8b67a336afd58b735249c05a1ee11473e007e78bd50",
	48:  "e2a85c9ad768a139acbe892a61d605149e0b071243d4bc309de7add58b3147cb",
	49:  "e2a85c9ad768a139acbe892a61d605149e0b071243d4bc309de7add58b3147cb",
	50:  "8dac4ca3661dd46f1bc2e87b493e957bc51fd4b3acb141765848c181f1e87d27",
	51:  "a8c91a9d420470bea7576a8556c010ea49503b09181d23787d450820e5ec6a26",
	52:  "cf0adefb181366e319baf51afe6ff93ac81a5256a75d93b7c159ff04cadd404d",
	53:  "17bda34cea3fa89577120eee7fa96fd83365f45aff5228d0cd1c5831940987dc",
	54:  "858866641fd6fadcdde4ad14c83488fc083a2ef2c2ba6db726ee43822d9a98e0",
	55:  "858866641fd6fadcdde4ad14c83488fc083a2ef2c2ba6db726ee43822d9a98e0",
	56:  "2cf1632d2fd23f39d1457dc95d6426e22883a528b2ebfa83a902634400c8790c",
	57:  "8b75469920d126ed9727d23b1d42f6ca8120ed87e90f0f517b30f5b8880b3d40",
	58:  "ad0572811b2ab79e0377a2e5e3b307a74b756454e8b59c368784b3216414c490",
	59:  "ad0572811b2ab79e0377a2e5e3b307a74b756454e8b59c368784b3216414c490",
	60:  "dccbc808d7cfc4d07ed3b4b23206af115b8abaa0fddb58df3044198116e94bd6",
	61:  "1d2858b0ad9ad70d871e945e192d5d878d02ca7d38db36bf1b4eb02b42266a96",
	62:  "b80c42a5a3fade36d600eb2df91dc677208d2b4686c6e84c2a9e7eb40f2c2778",
	63:  "e84f562558f1d281912b7c8b1134f940f2e07b75dc0ecc20fba0be299d140562",
	64:  "9f69cefed26fa8836c2a0d9e698c44257a74b89bc4dfbd3e017113a40f2ce731",
	65:  "f0c685799b571ce9f850704d63567d8a5494fa7f14b18ae53a8c04547d38d58d",
	66:  "9043aeed486e785f42be9b755092bb7ab1b355f69a6af3623b1ac100e5ec840e",
	67:  "18892061d4b9e0b63537021fbbb20cd1ec31ed5e4da45281facc741c79d6eaee",
	68:  "1dfec41ddd8c26091d807cc579343e0a971e520cbdcc3a92758159682f231512",
	69:  "50e21e9f710f459490490405c7bfd3942d33c1af3c4c17689780f5c430c0cf05",
	70:  "3e8a4be91ad3c36389fc66bb6b507349a54e0bf9329731ab2f255c22ec6c2846",
	71:  "eab03153169d7e4b170b9cbcca4bf6232ae44606d6aefe42b88c7c68b156179e",
	72:  "8318cdae2a8571ff602e81224686c4caf989fb7374ba003c37d1cd6e33ec870b",
	73:  "89052ff80235a7bf57fa645d3bee2fd62ebe44b3d1c93f788b5c33668666dc8e",
	74:  "958b9c32b3e7139f6534ff21740c536f9addf12734411f5df96f96043ecf6268",
	75:  "8dc9f309e454ba4bcd58d1f30b0bc5cfee87e985dbfbc7f37d33753f647cab5e",
	76:  "bb414611395a01d25a93ab15ae94a73bccf79933c74050c9326270d1f6a5f55c",
	77:  "b70a59006733d287234eaf68d01da573646a20b5c186bf30239e4c5f6aa6fd34",
	78:  "687030997d3fa416cad0da8f675e5e1de109afe330fde614c622447c174ffd46",
	79:  "32b2dacc2a578bdd33de07dadf74c7a1d7fbec7a92ea4863d6e312516d2d2fb5",
	80:  "9795236bb70c61b8ef9a1278f43890ca4a033197eb9bf32cba3d9403c8a0f795",
	81:  "97ccdba14a5b09d9b208be25e9c9889ec0406a64b1144861b44cb8826ec98aa3",
	82:  "744be8a3051fc286d9a98a491856fd908c3a75effc29a5ee4f43b881909b1b33",
	83:  "95eda580dfb5b8d10e0f138efc8e8cb5cfbd63341306ff118c2a160271e4d646",
	84:  "586bf18efb8f03d23e6539d77383930249c5ecae2440cc0ebbca6faceb4c4209",
	85:  "2c8d57d5a8f21f7c12ebce100ce28a7fda62d671abee0da1b299f2ce3e0d91f5",
	86:  "b91de8bc77dc306e12876191f060222dc124c3d0307c85f26f42e9fb15a5da04",
	87:  "01dd0c70e9312111d2d39a41bcb1986f8367d43192d11f2294468a7eaa7d63f9",
	88:  "f7c305eb31c5b9df2a9312d18c2d307ced9ce2ee41ac99215ae8c9c53896a739",
	89:  "4577534adc3952fbc812414b3af8bccfdddee8867fe8403753d0a32a1803950e",
	90:  "ab8e49f55192e9ffb1307c9698dd8f8bbd7ff2b0602b8fa0c4a65860b7b3ca24",
	91:  "942ac458780a9752950614666924159bf9d822b76c1308dfef5467c6b0878514",
	92:  "2bf68285cc88a230a9b07388227f8d4411190cf2aa8f0f404278e2b7dae6a90a", // the insight stage removed
	93:  "31e9a486f487d285085c766fb292292816f1767df805c551641657f87cacd99c", // the call layer stores no build time
	94:  "52ef5cf617abc83b35ff41254263507a8b016274a71cfa6529ed66f4311d1c19", // the manifest's failure table
	95:  "2a8b17a384a98a2cb74f00b7a2abdcea842414f8931195e652936fb9ad7d5442", // callable values on top of the failure table
	96:  "82b5756fa3f5ea329a03a2b01d9c57cfcbbe05df76d5a06265d476ef3015b813", // the reach run's record; the call layer holds no liveness
	97:  "82b5756fa3f5ea329a03a2b01d9c57cfcbbe05df76d5a06265d476ef3015b813", // layout unchanged; released with ModelVersion 114 (OpOperator flags)
	98:  "c55f6fad6c3db509d993f22342219905b833ac1bebfe0cbdf57e5e4a924f6362", // AcrossLibrary.Read: the variable a library row's read uses
	99:  "c55f6fad6c3db509d993f22342219905b833ac1bebfe0cbdf57e5e4a924f6362", // layout unchanged; meaning changed: an escaping value\'s caller set is never complete (stored reach record)
	100: "c5dd05c8c854ff477bd3df1bc87e6c6fae905e0896cfd715122b43fa58c6a374", // signature trees, Absent reach record, graph index retired, accessor output without member positions
	101: "69b61614b084c14b8fa0631609a8072e3e870574a0af94f65ced3cb4d2fff529", // 100 merged with AcrossFacts.Values: the value classes
	102: "5c064e560f7fa113464fcf06e2f4cae523f105ebc40bd087ed933088f867985f", // HierarchyPostings.TypeKey, and HierarchyPostings in the stored sets
	103: "f33d5d40d6954219b0b7d924088bd0e43a603e9c3d4e9c02620b2466cba010a7", // untyped member calls: fallback basis name-arity, methods listed by name (DispatchCandidates.ByName)
	104: "5d89d6dbe42fd5839ad9534b08972b17a8a88bc1c8c6f35f1a2d4da36d11fb22", // 103 merged with the wiring run's record (WiringRecord) in the stored sets
	105: "ea191220776dd157ddb23ac873c9b9c01faf90725eecf85a055f8aead82315a7", // 104 merged with the similarity layer's record (SimilarityRecord) in the stored sets
	106: "e91f64e8e9a3dea90775330d88d72699abd61d1e05f2da0221d1d544ecce5e2c", // index-rebuild 105 merged with lang-final 98 (Types.Bits 16 bits; file fragments: visibilities, state effects, overrides, storage slots, using-for, per-type slots and bases; HierarchyPostings.Order; DeclFlags 32 bits; Syms.Overload, LinkNames/OutputNames.Overload)
	107: "aa2c738f1be237927395617079afc3f979147a97445669a65cde779c15f1ab22", // the below run's record (model.BelowRecord, KindGenBelow)
	108: "c156e90b5261d1e27fe17d29c7dbfce239e2add577875715dd2743006c8f7c13", // AcrossLibrary.Base (model 129)
	109: "95945e726f7d18788e189e650a9af41cd78fb13d9b198da921f016dc68cbc6fd", // ManifestRecord.Languages (G-GENFACTS)
	110: "b4dca0f873514e1c84a3d1e6083ba1be01f26a6f93fbdf4ac14992bac1c71c35", // CallLayerNodes.CalleeOpen: a callable's calls with an open callee set
	112: "9a3157a5c83faf40ef523a703cac96e29de77e828807e952826d9a8426de6c65", // index-rebuild 110 merged with fix-publish-2 110-111 (BelowRecord.Read and Escapes, ReachRecord.Creations; its own 110-111 are not recorded)
	113: "473a64b0e9ff1c0ae0b5845f59a835f90b6cfdff7a05c0e3840fd674f85deb91", // AcrossLibrary.Part, EffectOperands.Field and Method, NetworkRecord (KindGenNetwork)
	114: "74ff540f2373607915e1c413815930a053c99c1e9240768b0d6ef9d28769793b", // NetworkRecord.SentFn/SentOp and UnmappedSentFn/UnmappedSentOp
	115: "52902945731347eb7b9e6342b8d57d71b34b50ae6440f3b88cd1a4db18fe56f5", // UnitRecord.Failed: translate sub-units that failed alone
	// lang-kit's own 113 (AcrossWiring.HandlerOp) was 21415b40c881fccc97b3e69dbf7a4f63436f6874a7f665e6c91d162b732822da; it collides with the number above and is not recorded
	116: "b2dff9016537d02d233c371233e19c394f88161cf9d5dda713819f2bb96abea7", // index-rebuild 115 merged with lang-kit 113 (AcrossWiring.HandlerOp)
	// multi-repo's own 113-114 (ProjectManifestRecord; UnitRecord.Export, UnitTable.Export, ExportRecord) were ce6fdb25…, 4a7abfa18ff0295bf4ddea093d653f1e833dade7194080bd9dc1e91bf6e83ed2; they collide with the numbers above and are not recorded
	117: "729b7147256363a75279f9968a4f024b5bff02e37ac6a2eaafc480fa0cb01539", // 116 merged with multi-repo 113-114 (ProjectManifestRecord, the unit's export data)
	// agent-iface's own 116-117 (ScanExports.Flags ExportHoldsInPlace; Derived.Covers) were 3f31df99…, 2079befd…; they collide with the numbers above and are not recorded
	118: "7d02d9df686ca227bba47c87c2fdf837df852b3202ffbba5c96ed2956573916f", // 117 merged with agent-iface 116-117 (ExportHoldsInPlace, Derived.Covers)
	119: "1e24129d3aca872ef7b0ea33fe41eb27343cbc2f0eb3fafefec8cdae1657227c", // PredTable LenTrue, LenFalse
	120: "b220f6e769f189a549a5562d38358dfe44f7327b5d2a042b4dc475ead4f83795", // wrapper registrations: PathParam, HandlerParam, MethodPrefixed; WiringRecord Inst*
	// lib-summaries' own 119 (AggregatePortion.Inputs, M65a) was ed20d971…; it collides with the numbers above and is not recorded
	121: "5144c6c49ea425d901063ef7995ef60f5ae14e9af17baa70684242340bc897e2", // 120 merged with lib-summaries 119 (AggregatePortion.Inputs)
	122: "3321e5848b0edbb22640bad8847140534eeb1c1c6d306a07b97b237ed33afcdf", // AggregatePortion.Demand, GenerationAggregate.Demand (M65e-g)
	123: "f108ba13d949fa21f9be15bfa0894446439392c9ab40eea64599a43d2ee124c8", // UnitRecord.Head and UnitTable Origin, Library; LibraryCallRecord (KindGenLibraryCalls)
	124: "c8c8b8ff8c7dabd1bae055b40e7ffeea11592361c49d2ecf61cee15a896c28ab", // UnitRecord.NotImported; AdvisoryRecord (KindGenAdvisories)
	125: "a24175768a5d006b5fe8b7fc917dbcbed6a5735f84ec21565d65cd8b37f811fd", // LibraryCallRecord: summaries per callable, sites, argument specialisation; AdvisoryReach
	126: "6fa3edb488f555e13d16883f7934d456b82ddab8a5d9f2aa33085622dae66f75", // named columns: a manifest states its generation's names (SecNames); the layout hash covers element fields and the enums leaves hold
	// the open marker's own 126 (ManifestRecord.Values, NodePortion.Reads, positional columns) was 113c3261…; it collides with the number above and is not recorded
	127: "b74fd088ce203e1998c2381dcf45577df7b97a4bfa0d65de93bd34e06067077a", // 126 with the open marker: the value sets are generation state (ManifestRecord.Values); a fallback node stores the keys it reads (NodePortion.Reads) and no candidate
	128: "7aef632917cf931b749a3b10f8b7a9afe3dd8392524814c8c9cef3c721b390f0", // 127 with the scope a run reads the checkout under: ManifestRecord.Scope (ScopeTable), FileTable.Scope and ScopeEntry
	129: "9a6686900f06e96bc8e2d2aafcba270c6ff8d7d13eb2088b925fff72c10fb331", // FileHeader.Access (a fragment's declared access) and Visibilities.Scope
	130: "3c1cf4ab053acc82cb7871760808c903a3b9f69dfca83969d25a8d8e2afb889f", // FileHeader.Values (what a fragment states of its declarations' values)
	131: "98ac0378123bdd23671f7ab97ea64a52fc2ced1f8ac4404dbc52732285811335", // TestShapes.Bodies: test shape rows of every test-file callable, counting the closures declared inside it
	132: "3a91eee44e78e44e1c9745f923d22c0e194520b11ea8582e06fe991f3bc06752", // 131 with FileHeader.Signatures and CallArgs.Name (what a fragment states of its signatures and keyword arguments)
	133: "887b8039d71e8c69ac5998dd0e200b962fb641c0a1e4f3632719594571f54b37", // 132 with FileTable.Conventions, RolesStated (the path-convention file roles)
	134: "1cbc6544aa10747f0af2647ae100ac3f5fa29a067ee93f91e09569ab7e40bf11", // 133 with Body.Expansions and FileHeader.Expansions (the ops a macro wrote)
	135: "c5443133190e5c3224879bf6485a852546a9f22182986fdc2ceb7844df04c72d", // 134 with Modules.LangVersion and Toolchain (a module's declared language version and toolchain)
	136: "f193921b91646233c6a2ef4a68574381c50288bfd6a6a63a686987fafa703f7f", // 135 with AcrossFacts.Access (a Store or File call's direction)
	137: "29a341c1854eb72435e026f5a85e7db3bd4d7259374c8024e9441031b9252602", // 136 with the closer record (model.CloserRecord)
	138: "3f32b0a494a73f89d8be2c1186931fde21658e318ad80ce06d72e1cbeda12d8f", // 137 with LanguageTable.Effects: each language's catalogue effect coverage, model 165
	139: "2b43353c9847c94965bee63ead6e3c7a7697c59502951d754583baf649f7a9d2", // 138 with AcrossFacts.CalleePanics (the calls whose callee's rule states it may panic), model 166, and LanguageTable.UnruledOpen
	140: "b6c292f144e1420bf24d924b4dbcbaac82cbe4c12b265fb3c9e73290222ff671", // a layout of the model-s2 branch only (the sync record in place of the closer record), never merged
	141: "ffe7fdd7331254ece5f661dbf076777410888d326b225fe6c327a5bbc27c2f3a", // 139 with AcrossFacts.Events, the sync record (model.SyncRecord, KindGenSync, SecGenSync appended) beside the closer record kept for older generations, model 167
	142: "6d6269a1e5935cef37e5f49dccb4870c1a9ecea891ef62d8927c9bf62f3ab83a", // 141 with LanguageTable.Events and BlockingIO (per-language synchronisation coverage, blocking network and store calls), model 168
	143: "adc719691d033c0dc51aa554a1ca7f4973f7f4fe1ae527297fc06af8ac2ae95c", // 142 with ReachRecord.Dispatch and DispatchWhy (each dispatch candidate row live, test-only or undecided), model 170
	144: "8279546b7089a20f23c93a096abae5e2d3f87dccc23910d62458d6be6ae71c2d", // 143 without SizeRecord.Head (what a unit wrote in its run is the run report's, run.Unit.Wrote), model 170
	145: "103f84325410418d61a7005e124167befbae45ede13b7cddd34497614703c4cb", // 144 with AcrossOutput.Unresolved (a part's groups stopped at their work budget, each with its charge) and AcrossHead.Work 64 bits wide, model 171
	146: "05a1912856cc977fd32572485e332c748e562e93bf611b5896f870486d3964bc", // 145 with ReachRecord.SiteClosed, model 172
	147: "d81236472317d2d807eb0f079ee01364fb9a83645b5a8093623197717f09c30f", // 146 with TagKeys.Default and TagKeys.Role (a field's default, a struct field's prefix), AcrossLibrary.Flags in 16 bits (LibFieldFrom), NetworkRecord.Payload, model 173
	148: "6ced1b12f2b9fcec8a1bd3abc267e97406738b7f2d7fd6a8a677aea60dbd79d9", // 147 with AcrossEvents.Below (an event on what its operand points at: a guard's lock), model 176
	149: "234816df78f1c4b1e77175d88e1356f7e95c38ff1493a302f4d9a4e9926652ff", // 148 without NodePortion.LibraryHops (derive across applies a dispatch node's library candidates' rules at the call), model 179
	150: "9bcdbd9d22981602b126d2aacfcb7eebcfb9e3f744e7b79b38b54937b797ed5e", // 149 with RecoverCovers.Filters, FilterTypes and BelowRecord's Typed rows, model 183
	151: "9d029a0ac1a0d3958e6ac87f3a396652a22a08a038ef1bfeadb3f5afbeee4e78", // 150 with ScanRefs.SuperPkg and SuperType (the bases a unit's super calls resolve through), model 187
	152: "00450aa18aea951c172dfe6c5adfc92dc75d388aafe2b75f7645b1cb7dba95f8", // 151 with AcrossPrev.Order (a Prev row that only orders its op), model 189
	153: "3aa89f4d1fd9a90774d9d922982fc2d68ab57dd66d4bdc3e4d00a17b9d3cab94", // 152 with BelowRecord's Kept, Held and Fresh (the callee escape summary), model 190
	154: "e5dcda36b0f1803af0bf19a9626990f1590cd9a47e19fca13187b02d35601c58", // 153 with ScanRefs.MemberPkg, MemberType and MemberName in place of SuperPkg and SuperType (members resolved through a type's method set), and a class's extends base (ScanMethodSets and RepoTypes BasePkg, BaseName), model 191
	155: "3f5a6223f5f5fe5f9510238727bab14edb0435e979553948c1d0a7d96d4dfb9b", // 154 with LinkScan.ExportNames (the names a unit's modules export its callables under), model 192
	156: "123a336092bc5d7f5403086c2e781bebaab61c5ab3d5728c8ef828aa0b60f5b0", // 155 with AcrossWiring.HandlerGlobal, model 193
	157: "81a916effd55f82f063f763aa747427bb18d6bae0e401f602412edb5cb095c51", // 156 with BelowRecord's Runs (the run summary), model 194
	158: "fa2bc4906a7ca7743cad18772cd726bf05dcbe30d064ba0ba27041e36dac4c46", // 157 with TypeSurface.ByName, model 195
	159: "bb75726ecc53a4aaa97504ed4afa7298719fb91357b577c9ffd14be6e3e8bf25", // 158 with FileFragment.Schema, SchemaConstraints and SchemaNames, the persist record (model.PersistRecord, KindGenPersist), model 196
	160: "fae885b507c614ada9f3cd800b0e326f88c132711530f4ebf282375ebcff844b", // 159 with UnitSemantics widened to 16 bits (UnitIndexedMaps, UnitEventLoop), model 201
	161: "5ca42f1296e43ce9606e6b7e522c93e7ad861d8fb4e41646ad7e0e0697df5bdd", // 160 with SyncRecord's Queue and Point columns (the queue points), model 202
	162: "1c0f1a5d40534949e496342f8353f80c9af486e1ab209484ac15bdfcd625f206", // 161 with AcrossLibrary.Member and Invoked, LibraryFlags widened to 32 bits (LibRejection), model 203
	163: "89340d7bf323d4e1ddd2b9b4152210ec55c07a940e5a7ed6e54bac2fbcb5a98c", // 162 with AcrossWiring.KeyOp, KeySlot, Keyed and Source (keyed items, a request value read's source) and AcrossLibrary.Held, model 205
	164: "a3616dfbcbaca21d9d861318eff35c762383518a50fab5139a5ca21554a3494c", // 163 with BelowRecord's channel alias columns (ChanElems, ChanOpen, ChanRecvs, ChanSends) and value call columns (ValueNode, ValueOp, ValueCalls, ValueCallee), model 206
	165: "5be3377b4d953ce8a46bce06cff5c6171b289c138a5c47221b775faf3651a90b", // 164 with BelowRecord.ReadAny (the read-below set over every call, bound or not), model 207
	166: "b86510b8f731abfdc656b046726a9e7025b9d832466f1808f23cdd631c5de2b2", // 165 with NetworkPayloads.Written (what a setter a library call makes writes into memory: a promise's resolve and reject), AcrossWiring.Owner and Listed, model 210
	167: "e3366a29f430f2fca03a9fa42f882055053ccc402e0252c4d89d1f459d84895f", // 166 with ScanRefs' operand callee columns (the named types of other packages a unit's calls hand their callees), model 212
	168: "c60af2447189aa270c606793de7d4770181571bc612eeb2886ee7c115667409e", // 167 with the language table's Format column (a data format's id, not a language's: its failed units hold no code)
	169: "e396de1489d54b836c060e902da0e6838e693f8c9c8c02488117e9786cfc8c26", // 168 with ScanMethodSets.ByType (a scan's type rows in (package, name) order) and the derived per-body facts InLoops, Cleanup, CleanupOpen and BeforeDefer, model 214
	170: "28b34304b30b6a325ed5506b3b5927f4c95b863802f3be76ac70aafc8f6520bd", // 169 with the derived per-body Receiver ops and Exit guards, model 215; with AcrossFacts.Paths; with 169 with PredTable.Merge (the short-circuit Merge a predicate row states), model 215
	171: "4063cd8e18ca9b430bd230eddd17d481a0ceefe033aa68191bf7d44323969bbf", // 170 with the derived per-body Receiver ops, model 215 and the value classes' use identities; with the predicate rows' checked field reads, the derived per-body Receiver ops, model 215; with AcrossAccessPaths.Key (element steps)
	172: "7316d80d3fea427fe9a8ef0ab175fcbd39f770a63c17d4fed733194512cfd3cc", // 171 with BelowRecord's key sets stored as the condensation they are unions over (per component its own keys, Below and BelowComp; ReadBelow, ReadBelowComp; ReadAnyOwn per Set component in place of the per-node ReadAny), never flattened
	173: "479fed68d05a8bc4af431b32e97f05d0dbe311449571cf8b1bffe280301e9262", // 172 with AcrossFacts.NoUnwind (the operands whose code raises nothing into the function)
	174: "8d891c8cfe6df2094c1852934135cc8f5fdf79d31e685c6ee4720a97049cab05", // 173 with BelowRecord's def-use edges (Skip*, Spawn*)
	175: "11571a3ce13fd8f2e22549acc53d66dc01083584cc82daedf2a5163993406117", // 174 with WiringRecord's Wrap, Chain and Full columns (a route's wrapped-by rows, chain facts and full paths, computed once by the wiring run)
	176: "631a838963a76d9b4faa9367b6667282d3b724d21cf1f53cc696047d457a0c4a", // 175 with the names text hashed into the layout (layoutOf): a names change, enum and bit value names included, is a new layout; model 222
	177: "4f1c205df9195cc26436063244823ba86a41820ed7409cc850735d82f2e1fdfa", // 176 with the Lacks reason on the wiring, sync, network and persisted-data heads; model 223
	178: "c0d3b6f756e59c5c822b792a1daaf835006b86486cf18f10299f5542e05224c5", // 177 with Body.Discards and FileHeader.Discards (the values a Go program assigns to the blank identifier); model 224
	179: "69b969e600675d2a093d0bbce6a4cc8abe7f94578ffc026f53976338e9191dc0", // 178 with KindGenValueFlow and SecGenValueFlow: the generation's value flow (model.ValueFlowRecord); model 225
	180: "2119728a055a1ce3fd10116bd7f9ceaa0beb976c1689c4b3b6a955628cff84d8", // 179 with ValueSiteInvoked: a library call that invokes a value it is handed; model 226
	181: "d0804114e5ac63acb9244521a5b3c7a7e5c133e2864053424ba1fa394b1386d4", // 180 with ValueFlowRecord.SitePerDecl: a call reading a field's per-declaration place (fields per object)
	182: "795599d32b6af4467ed0f72552c242303816094d0ff41762df5706a6e60c407a", // 181 with ValueFlowRecord.ChanEsc* (the channels outside code may hold) and close sites
	183: "2b542a53d64c21190cfd838127093b19673981a6c6d61df0adcf53cf58ed29cc", // 182 with Decls.Match (the override slots a Java method fills), SymNominal and the Java front end's names; model 229
	184: "ec37f294c4fbb2a2312e4ea9c22ed07dab174b1687759151e1bce1038bf0cc27", // 183 with a 52-byte blob header: no model, shape, language or derive version, no catalogue stamps (blob.go unstampedFormat)
	185: "fa9bcf831063bd8f1b943f0c19979227d2684ba087ac07907258624983d5e808", // 184 with DataValue's Withheld (a value its document kind declares secret); model 235
	186: "69867737efc0b9b9df13d3b9c66ea33046fee9cc0fa3753adfa68783f023d101", // 185 with EffectColumn: the destinations a call writes a row's output columns through, by position; model 231 (EffectColumn alone, without TypeNoMembers, was written as 185 too: fd7e28b505f2bb8a02a605a122d28c853580993a68de45e970ae5348ac7e5d9b)
	187: "6e705bd04f328d3d92c4a8a811e3ccd20b0a4129cd891f45aafa4bb14dc0f0bb", // 186 with TypeEscapes.Unseen, Written and Stored; model 232
	188: "aac52d4a87cf690900f316e443835dd48971758c3111930fa5d68f9d96abbf31", // 187 with TypeEscapes.Stored a reason; model 233
	189: "83e0c2dee594017ad86ff5260f75920b17592f7ec30a65153f8497b002fc7642", // model.SymStatic: a member chosen by the static type it is called on; model 237
	190: "b4b73cad4fc3793df6d91cd9144887a38c15c59343ace76d29284ca602003fc7", // 189 with DataValue's Withheld (185) and LanguageTable.Unset: what a field nothing set holds
	191: "352a85798f5b7f7762b45dcdf8530d4f306a8bf70592be848023e3e68597e65b", // 190 with model.UnitPlainKeys: a language in which selecting an element by a key runs no code of the program; model 240
	192: "ea03d0119edb9280ebf6b99b5aef3dc7cf481bf692020fc5637d50a7d329e528", // 191 with the key roles KeyRun… and ValueDefault: how the program of a data entry's scope is run; model 248
	193: "8c61c2d82e91cee4e7d6a6edcb5af96e6472912933a5c30dfa6b1362de76d27e", // 192 with the effect roles EffectExpected and EffectClaim…: what an assertion claims of its operand; model 252
	194: "a846ebcbb9b83dcfe4c16efc3fd80d213b2039dc55f125033782952bc2790b85", // 193 with the key roles KeyRunMount, KeyMakes, KeyMayMake and KeyBrings, CellImage and the program start record (model.StartRecord); model 254
	195: "4523506f6dbe8a1b1347b25a31379d0fe6f374f68736417afb15c66c59fbf882", // 194 with the rows of a makefile (DataScopeTarget, KeyTarget, KeyNeeds, KeyRecipe, CellMake), KeyRunsTarget and StartHead.Rules; model 256
	196: "889b97a34a33d47fc119e649d8dcb5a2073d02608fe4d285f10b568d4ea1330c", // 195 with model.ScopeChanges and the key roles KeyRunRestartWait, KeyRunStartsMax, KeyRunStartsWindow and KeyRunLimit; model 257
	197: "475205d7aa4619a792abb62ef248acd140001b17a2be1230130743bd92b9ec81", // 196 with LanguageTable.Profile, the dialect table, FileTable.Dialect and FileRows.Dialect: what a language, and a dialect a file is written in, does where languages differ; model 258
	198: "def1e46dacfd2023ab815bffab2fdfb5ef102ba0d0d6e91592c115ad93b8f1bd", // 197 with the build settings and compiled files of the modules, their scripts, outputs and package manager settings, and the commands no program runs; model 259
	199: "982ece5aadad60b67d0fd80033cd44fe91a49393b8adefa72c5a1805d2744f63", // 198 with when and how the steps of a workflow run (the key roles KeyRunEvent to KeyRunVaries, CommandStarts.Scope and In, DataScopeAction), the operands that limit how long a call waits (the effect roles EffectWait to EffectLimitNone), the settings of a Cargo profile and whether the builds of a package check overflow (BuildSettingOverflowChecks, DebugAssertions, Panic, PackageBuilds), the names libraries publish their declarations under (LinkPublished), and the commands of shell scripts (DataScopeScript, whose name is the shell the first line names with the options it gives it); model 260
	200: "7a824453cb803c680d7bd88f2a790984c0b833a53e2b07093a0cfa26211ef3b6", // 199 with the calls of chains, containers and tests that commands make and the settings they change in files, what the steps of a workflow use and publish and the secrets they hold, the commands no program is followed through (StartUnfollowed), what a library callee asks before it returns or invokes an input, and what it decides or stores that no condition tells (LibrarySummaryConditions, LibrarySummaryValues), the library functions a repository's types give code outside (LibraryEntries), what an assertion of a test states about its values (EffectClaimApproximately, EffectTolerance), and what lifts, scales or delays the limit of a wait; model 261
	203: "8ca547cb9dcbc6317b4f94394742a60957dd127ba93492ab59af714946a81086", // 200 with the values of environment files not stored, only that they are stated and the names they refer to (ValueWithheld with Refs), and which files are examples (ScopeExample); model 264
	204: "960b0d65b140ce48729aca7171a83718b0c27b0ec8b18103033569ef9b2d0a81", // 203 with the constructor and the parameter an argument is written for (model.CallArgs.Base and Param), and with what a library function writes (LibrarySummaryStores, LibrarySummaryConditions.Store); model 265
	205: "5fc2f07e9f52594a560020c9cf825eb31cb0ffe4a7ec24f3b1e94b2f75e5f6e2", // 204 with the programs that run each command of a package script or a make target, and the lines between them (CommandRuns, CommandRunPlaces); model 266
	206: "b7cbc715f75ddb969665859985c64f6271bdc073b2b1abb07d031d0fde4439a0", // 205 with the effect roles EffectSyncOption to EffectNoSyncOption; model 267
	207: "c51d2a7829255f3a54400f65a1f5ebd58fe054b3e19084550047dbb60441f7a5", // 206 with AcrossWiring.PathParts and the effect role EffectDocuments; model 269
	208: "1a9d149b24c3abd403d4687427182d427e93d49ef16e35867e3448bc14cc4641", // 207 with the use scopes of model 270
	209: "9c01f1131bec200e452dc125b3bdfa196c7802659f3ad62c67baddc72af3bbad", // 208 with the effect role EffectCommandLine; model 271
	210: "9ee5903c9a5fa730f7e5c1fe8fd2bd25f66fe72cde877589a70ba0fdb0f5fdf4", // 209 with the base kind Prepends and the hierarchy row Before; model 275
	211: "fe73f72115d70032f6f55b171e67a623d308696b766b39a2785aea17c98d6de4", // 210 with the front columns of model 277
	212: "761f09e91ae6badbb847cb1bca2e989425442fd43d73a6a977c0d44661da5465", // 211 with the effect roles EffectCode and EffectModule; model 288
	213: "058a44fd431623b18c72dba9e42bbd947ab7305a2f9749507ecf4128d3120958", // 212 with the effect role EffectQueryPart; model 294
	214: "50f79d6c1a84e109d6229508eff7a7cb628fa22518ba04dbebf68ef10d4e2234", // 213 with the library flag LibFieldBoth; model 299
	216: "04ecfd1785eabe83d55994fa76336891ad154248f13156fb5d1b7bf5b836a196", // 213 with ProfileRows.VariableAddress; model 306; 214 and 215 are other branches'
	219: "87bb63857094ae5deec3e8bf9b280964b9bd7e91e64936c7aa10be25021ff7c1", // 216 with Body.InterfaceTurns; model 309; 217 and 218 are other branches'
	220: "16a4f4a10c7c583c4dfb19210dec21cab2f6f375b6a1fd14293ece7e56d56ed9", // 219 with Body.Prints and ReasonPrintedValue; model 318
	223: "48b1355df6ce1f492a6bf66d7a403b732dff316e58538d7f8e1333b7ed282659", // 220 with ProfileRows.Subtypes; model 321; 221 and 222 are other branches'
	224: "462886c64e16ea8627dac1c5f100676b3b151e71548d9dbf1bac700ef1ad51ae", // 219 with SchemaConstraints.Condition and Line, the persist record's ConsCondition, ConsPath and ConsLine; model 314
	237: "d952eaeeb11ada71a71efa7ec17b4de9bb77def884c8ec3b77f7aefc728e1e14", // 224 with Profile.Subtypes (223 on its branch); model 327
	244: "7d9a5aa9f1ac496d8e17c82e84ee184e3a8ec2eff64e99b8ba2dc4cd489011a2", // 237 with the declaration flags LibraryCalls, LanguageCalls and UnimportedExport; model 345; 238 to 243 are other branches'
	246: "06ee55cd648edfb475055eec214007146b40f12b3a179db1b378898564df57a6", // 237 with 16 bits for an access's flags (AccFlags)
	248: "903d1833d715a3839977d125bf42113ed37ba28f6fca76b47c0cd5a0511bd445", // 246 with the three declaration flags of TypeScript's 244; 245 and 247 are other branches'
}

func TestCorruptionIsATypedError(t *testing.T) {
	good := sampleBlob(t)
	b, err := Parse(good)
	require.NoError(t, err)
	sec := b.Entries()[1]
	cases := map[string]func([]byte) []byte{
		"truncated header":    func(d []byte) []byte { return d[:40] },
		"truncated section":   func(d []byte) []byte { return d[:len(d)-9] },
		"bad magic":           func(d []byte) []byte { d[0] ^= 1; return d },
		"header bit flip":     func(d []byte) []byte { d[30] ^= 4; return d },
		"directory bit flip":  func(d []byte) []byte { d[headerFixed+8+16] ^= 1; return d },
		"column bit flip":     func(d []byte) []byte { d[sec.Offset+sec.Length-3] ^= 0x10; return d },
		"row count past end":  func(d []byte) []byte { d[sec.Offset+8] = 0xff; return d },
		"host order flag off": func(d []byte) []byte { d[11] = 0; return d },
	}
	for name, mutate := range cases {
		d := mutate(bytes.Clone(good))
		b, err := Parse(d)
		if err == nil {
			var body model.Body
			err = b.View(1, SecBody, &body)
		}
		require.Error(t, err, name)
		require.True(t, errors.Is(err, ErrCorrupt) || errors.Is(err, ErrHostOrder) || errors.Is(err, ErrNeedsReindex), "%s: %v", name, err)
	}
}

// A hostile blob never panics or reads out of bounds (ruling 5): bytes are mutated, then every section's CRC is
// recomputed (a hostile writer, not a transport error), so views are built from garbage; Parse, View and
// model.Validate return typed errors or succeed, and never panic.
func FuzzOpenAndView(f *testing.F) {
	f.Add(sampleBlob(f), 0, byte(1), true)
	f.Add(sampleBlob(f), 200, byte(0x80), false)
	f.Fuzz(func(t *testing.T, data []byte, at int, x byte, resign bool) {
		d := make([]byte, len(data), len(data)+8)
		copy(d, data)
		if len(d) > 0 {
			d[(at%len(d)+len(d))%len(d)] ^= x
		}
		if resign {
			resignSections(d)
		}
		b, err := Parse(d)
		if err != nil {
			require.True(t, errors.Is(err, ErrCorrupt) || errors.Is(err, ErrHostOrder) || errors.Is(err, ErrNeedsReindex), "%v", err)
			return
		}
		for i, e := range b.Entries() {
			if e.Kind != SecBody {
				continue
			}
			var body model.Body
			if err := b.View(i, SecBody, &body); err != nil {
				require.ErrorIs(t, err, ErrCorrupt)
				continue
			}
			_ = model.Validate(&body)
		}
	})
}

// resignSections recomputes the header CRC and every section CRC of d where its directory is in bounds.
func resignSections(d []byte) {
	if len(d) < headerFixed+4 {
		return
	}
	end := headerFixed
	if binary.LittleEndian.Uint16(d[8:]) < unstampedFormat {
		end = stampedHeaderFixed + stampedCatEntry*int(binary.LittleEndian.Uint16(d[22:]))
	}
	if len(d) < end+4 {
		return
	}
	binary.LittleEndian.PutUint32(d[end:], crc32.Checksum(d[:end], castagnoli))
	dirAt := int(pad8(uint64(end + 4)))
	n := int(binary.LittleEndian.Uint32(d[12:]))
	for i := 0; i < n && dirAt+(i+1)*dirEntry <= len(d); i++ {
		e := d[dirAt+i*dirEntry:]
		off, ln := binary.LittleEndian.Uint64(e[16:]), binary.LittleEndian.Uint64(e[24:])
		if off <= uint64(len(d)) && ln <= uint64(len(d))-off {
			binary.LittleEndian.PutUint32(e[12:], crc32.Checksum(d[off:off+ln], castagnoli))
		}
	}
}

func TestDirPutOpenPublish(t *testing.T) {
	ctx := context.Background()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	data := sampleBlob(t)
	a := AddrOf(data)
	require.ErrorIs(t, d.Put(ctx, "p", Addr{}, bytes.NewReader(data)), ErrAddress)
	require.NoError(t, d.Put(ctx, "p", a, bytes.NewReader(data)))
	m, err := d.Open(ctx, "p", a)
	require.NoError(t, err)
	var body model.Body
	require.NoError(t, m.View(0, SecBody, &body))
	require.Equal(t, 1, len(body.Locals.Role))
	require.NoError(t, m.Close())
	p, err := d.Publish(ctx, Pointer{Project: "p", Repository: "r", Commit: "c", Manifest: a.String()})
	require.NoError(t, err)
	require.Equal(t, 1, p.Generation)
	again, err := d.Publish(ctx, Pointer{Project: "p", Repository: "r", Commit: "c", Manifest: a.String()})
	require.NoError(t, err)
	require.Equal(t, 1, again.Generation, "republishing the same manifest publishes nothing")
}

// A callable's closures are found by the directory's parent rows, never by their names: here a closure named
// unlike its parent, and a closure of a closure.
func TestCallablesByParent(t *testing.T) {
	var s model.Strings
	in := model.NewInterner(&s)
	// rows sorted by name: a, f, f.func1, g, z (z is a closure of f.func1; a a closure of g)
	c := &model.DirCallables{Name: []model.StrIx{in.Intern("a"), in.Intern("f"), in.Intern("f.func1"), in.Intern("g"), in.Intern("z")},
		Parent: []uint32{3, model.NoIndex, 1, model.NoIndex, 2}}
	require.Equal(t, []int{1, 2, 4}, withClosures(c, &s, "f"))
	require.Equal(t, []int{0, 3}, withClosures(c, &s, "g"))
	require.Equal(t, []int{2, 4}, withClosures(c, &s, "f.func1"))
	require.Empty(t, withClosures(c, &s, "h"))
}

// leased is d holding a writer lease of the project, released when the test ends.
func leased(t *testing.T, d Dir, project string) Dir {
	t.Helper()
	pins, err := d.OpenPins(project)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pins.Close()) })
	d.Pins = pins
	return d
}

// An error of the store states its source (run.SourceStore) at the boundary that raised it: an evicted blob (Open
// after Delete: ErrNotFound, no errno) and a record that is a directory (EISDIR). errors.Is still sees the store's
// own sentinel through the mark.
func TestDir_errorIsTheStores(t *testing.T) {
	ctx := context.Background()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	data := sampleBlob(t)
	a := AddrOf(data)
	require.NoError(t, d.Put(ctx, "p", a, bytes.NewReader(data)))
	require.NoError(t, d.Delete(ctx, "p", a))
	_, err := d.Open(ctx, "p", a)
	var se *run.SourceError
	require.ErrorAs(t, err, &se)
	require.Equal(t, run.SourceStore, se.Source)
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, d.PutRecord(ctx, "p", a, "rec", []byte("x")))
	require.NoError(t, os.Mkdir(filepath.Join(d.recordDir("p", a), "dir"), 0o755))
	_, _, err = d.Record(ctx, "p", a, "dir") // EISDIR: the same errno a checkout read is deterministic on
	require.ErrorAs(t, err, &se)
	require.Equal(t, run.SourceStore, se.Source)
}

// A retired kind's slot reads "retired", never the name of what it held: the slot after KindGenCallLayer held the
// generation's graph index, whose code is deleted. Control: the kinds around it keep their names.
func TestKind_retiredSlot(t *testing.T) {
	require.Equal(t, "retired", (KindGenCallLayer + 1).String())
	require.Equal(t, "gen-call-layer", KindGenCallLayer.String())
	require.Equal(t, "gen-reach", KindGenReach.String())
}

// The similarity record's name names the model's code: its keys are written from model.TypeKeys, model.ValueOperands
// and the enum names, so a change there (here: a salt standing for one) names another record, never the old one.
// Control: the same model code names the same record.
func TestGenSimilarityName_namesTheModelCode(t *testing.T) {
	code := [32]byte{1}
	before := GenSimilarityName(code)
	require.Equal(t, before, GenSimilarityName(code), "control")
	saved := modelCode
	t.Cleanup(func() { modelCode = saved })
	modelCode = codeversion.Salted(modelCode, "a model helper changed")
	require.NotEqual(t, before, GenSimilarityName(code))
}
