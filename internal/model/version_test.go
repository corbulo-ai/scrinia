package model

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// shapeOfVersion records the ShapeHash each ModelVersion was released with. Changing a stored record or enum
// changes ShapeHash; this test then fails until ModelVersion is incremented and its shape recorded here.
// A later row begins with the number of the version it builds on ("240 with ..."): TestExposureVersionIsInTheNumbering
// follows it. A branch whose number changes in a merge names there the version it was merged into.
var shapeOfVersion = map[uint32]string{
	1:   "13fa6d0458747d0b8640c1864720a0a7cdf907ef2ef6e35c689bf289b79fcafb",
	2:   "42bbb512d6985b7aa8cd2005b137fb626c58128c8a41ceefc2c498e0edc5102e",
	3:   "e09fd7ddb8d125c2f07d6e4de25957b3c36b8c070e80fb5f02d379706ce2f3f9",
	4:   "16952ca8938257c18007b0a29814f71759c2b7c7b7f027b6a6f12f20dbf71287",
	5:   "7eac6fe869310afd5c2b10ffa0f4a32dda7636bf2dd39d67cb8c78c48e639687",
	6:   "8b2d6f51e733900f6aeefa38af44115954e11b88b4ed1d438489e14d3b27e279",
	7:   "1feddf59247c0662c96eb0690171e70c6f6c205cf8a9bb0452a6824dc5dc6d44",
	8:   "87a923a4409c2767e9aa97b570d21a2084e945030528b2157c0c1d225a816634",
	9:   "ca3d6fb883c5ebcdc8ff79b41684573fea047457ef98dea7a863d821f3a2077b",
	10:  "b0ffc7be7710e60390a52412d9665d06badd963780504c98fe65c68963ff5baf",
	11:  "5f4ea36ed3836daa31f27cc1591ad8318585ef378abc9bb4d14a5e2718955925",
	12:  "06268f60b7179516f64dea98edaf9cadc4b76343abda4179fe4740d69c607084",
	13:  "df27f9e8109a80c9f08266615b6b71419bc820106e42847240fb30b00e138d39",
	14:  "38859f2a4372fa2488bdcd39f94033e08e4d6957ce410d63cad7ec8a45fe1f64",
	15:  "a8bd0d755f87b3ad6ca8da2149eac17a82054a96e87066b0731552851172239c",
	16:  "2c821ca603522155bf4a7e43fd652d7717b85185911e8c1219b8ba282939c0f1",
	17:  "3d50f8b2417f964ae753ebac16ae462abb23db7bc662c8e89324823bb5ec52e2",
	18:  "883724b6de81f84f7c717367fcef7d638743b56a72059b6c48d6131a4d4e757c",
	19:  "d2a3486dc5c10abd7f65d963865bf8f6524e05da27eafae7fb85ae599c04d917",
	20:  "d7072563a9250631614aa7f0771e94a643f564510255cdc5a29e65bc1f04f988",
	21:  "ba77e26760bb46f8b61487184665fe2ac9ea8aede6d3eefbbd32b6be2afdc3d9",
	22:  "93444bb4e6d45976473219b9020d5d79374f4eb2d997ef894070fb6cde03048a",
	23:  "7490ffe782b11dd104602a4806f50c23f033b4632eab2e4fe49d4c5cb1bedccc",
	24:  "d1773f8e3bbd548a1e1e4d182685fbf7682e07259229f2e6bb6e459de946f812",
	25:  "7c172f475c4b8a36e05d48f4e4e506e0073438a0d981202fbfd8f22d8866708e",
	26:  "a89774b5d1f5c4a826edd0a88178802d83c414b3b6b590608db7b9d6a24e421d",
	27:  "43166f38dc20e05c27c941c17c62913b2df47ec65311349886f53103f4a78648",
	28:  "16cea554b9c3e7315f11a0abf3765ba31cc558dec2f90a9cfa6666e03f4b85ab",
	29:  "980f3bd7df7e68f95fc1babdb7974cf120388e6e369fb378afcdea5181ef70e8",
	30:  "73360115174fdc6a850ab2f519d4d59f0745bc494f7eb06195cafe9c21d796f0",
	31:  "4b4e3fc2429b1379eaf2398281663f3981ff5decb5d21ab68bc5d7a55faa8ffb",
	32:  "d28807a7236a7b647159617b734f60eba2e2a6fc71732d28c8c1c7b139a983a6",
	33:  "870fd2590a59f0c633ea1115fb74404696e78535001e1768b5ada077bbd74a35",
	34:  "f9da454f77437635a5696df3c7e3d2828b4a8c8b56efd7b3559a13c07ded2be1",
	35:  "e1cd2efdde64e3fe4f0d6875d92c0405a95538b1e97be9c793411f0b1f496362",
	36:  "60af16cad2373773a47b9332d30ced60e8c1d00390a234b29b2cdd1e0a20327f",
	37:  "6e46dc1b697ced965068d809500450ea00d2311a786fe4f2597691ca91b0aa03",
	38:  "cb3fe709d56b9c5dd1dfc797abc058219771911e0c4118c91f1ea7c051d51c0b",
	39:  "c6e8875e6e6f9ab6aa59b56f110291cac1d7a76b8dc512ba820b126f343b770a",
	40:  "7569561311578b93c9e9af689d4407ed24523115917d0129725b58d30f0ad36f",
	41:  "08def4f52ed344acd93dcd2b0b482b3a2f3852741878925c197856ba520bc569",
	42:  "829b8c82b8c1066fc604a972aa25d53366ba76bc630767300bc819abd9a096ba",
	43:  "142cb8343db00b976907d477d8ef228be611b00ac83bb190547526d57f165991",
	44:  "6cb904d86a2ace83eaf12af9c21e12b86525e7541f72652bc9f847a391f0c11e",
	45:  "257d70ccc47551555b9841fd4173051dd65325e2810c3d56cfdf8493009080aa",
	46:  "7c00339ad77b075c7d27cf75e90e12ae739773e1ac58c025decdce9d83730704",
	47:  "090dd6eeb9f8e47f64d8185c0b1bc4c867b5c40f311cdf9cbf39ce57d08b6a08",
	48:  "090dd6eeb9f8e47f64d8185c0b1bc4c867b5c40f311cdf9cbf39ce57d08b6a08",
	49:  "a6f3261dce69592823a2fd24346bd3b2ec6ed9407b3c5c2a16ab6018108640c9",
	50:  "f7d6dc242269d6adc1d149e81885225ae451bb319e4737635ef2441f3f77005a",
	51:  "16bbae75de320d96b055503aa2775e6a01355f90f1c689ae6905985bc136cac4",
	52:  "0c1780e403c0d53227c96bffc2a87553b0b4dde45b9a0079dd2c0a2ca251f175",
	53:  "6b63012f263e1a8d7c842617f7cb9ab77a280f7b59dda5a0a531e4847d6f8395",
	54:  "f72906937193666b49772855f90293d032d0d3dd0a67f5a7d7886fc11c7d28d5",
	55:  "c8df5feaa7628a1678e4878d7ca0d0eb71c950d856e78b2efe37a1db4ded1b90",
	56:  "c8df5feaa7628a1678e4878d7ca0d0eb71c950d856e78b2efe37a1db4ded1b90",
	57:  "fe8a609e71cabdd53be6a1b0ce56232f5aebfe4542a5fdd01b846611c707b440",
	58:  "5bdd0f957cb1572e563172131d685c9be72c7cc6a24153c86355ef289c8daaf2",
	59:  "a5596102e0774b79446e874f22a8a25b06288f86b7fe29020d2ba9c3563b3b1e",
	60:  "5990f69be0c2b075453ee2c4ace938836e796cf40fc930bb4256306d033c70a2",
	61:  "910d4bc640a0144bf61c9f9d3836156b8e29179dc70214f118f7f61de19d5350",
	62:  "abae4dbbfa58809f8d56f61255899aec5851f0a57136badd8ed4cc789561be0a",
	63:  "b8c2033265ed3728d3e5f5d6a03c1eba5490f9102eea3f2a46739dff04856168",
	64:  "453954dbcf5078651df779c188b439bed57bda5edcfa82d8ecb6542aecd2d568",
	65:  "0c79c62a9643003d9f7f8ca1914a18ae9147c14546f7b143af27d2afc86f9fe8",
	66:  "6cfbd202220a44e55ad082c8194bb3798d3f691102aaed55478f1896d604df16",
	67:  "df566b37f922c4ea1a18243e8f2072500c197e9b20d76d4f717110511e51660e",
	68:  "bff5ad705e98099bcf9b61f76aaa6742b3656d65b82c3268373816bf164a23fd",
	69:  "3a9aeb0bf01cc2be16695fd441d829913c92d18846aad310aaf2883e17ffb4a0",
	70:  "76e5e5e9ac1fa09c1ff42abcf9719b052554e4ac9389ddfb06f819079e4da069",
	71:  "7434ed34f98ddbdf173dfcdeb280806b5619bbb62781596830f61d33952ee962",
	72:  "0c798cb0113fc36f0805554a81a2863b9a6810f4b9f620df5eb1f73ac4c761dc",
	73:  "8f061d795328e016b3aa931441ed69154fd3bf1ff081cfa5c00a43b015173155",
	74:  "e841184b2cc4022ac3cbfb48d26810e3612488ef655f399beab2e82d448e8aa1",
	75:  "db9b99b77ff30fe222d24f58e76f4f0f6c5b358db7f92549365c05222dd38dba",
	76:  "eaf0acf191118e346b8bd0490cbc6d97e6a4479131f668f7ff0e17c66443bd63",
	77:  "7addf3b45090e97d14c2c25933fb73495bca1430b5199e799a9c6c7142fbd89d",
	78:  "be7c72d61a90edf6876bf0bbd6b9070979c9df45e02d093ed94f3bb4112447ed",
	79:  "cf81cb4bc92c8eded41403b3a78ce46a69fc64345675d0ada94bf4889acb627a",
	80:  "cf81cb4bc92c8eded41403b3a78ce46a69fc64345675d0ada94bf4889acb627a",
	81:  "cf81cb4bc92c8eded41403b3a78ce46a69fc64345675d0ada94bf4889acb627a",
	82:  "00bf883dae7450291e52c291bd805e6fa213377f3e40919771eef0f7e0927515",
	83:  "591b674c9dfc8e4f5b2c8f4595d98988fe94b27930e391e4c5540e96a24850c7",
	84:  "29ca3439efe04251a24027dea98d2108e5b41523ce5323efece1dbde72df42f4",
	85:  "d2148c65b7ccfba8f3838cdd54d02049bd71145815a18e75f40277e93522ed76",
	86:  "1b58d31213506a7d125446f48810f587899dc6235d914c76fbeff78abaaddc8a",
	87:  "8ec10215478df01175365e42d9d004fca1e355402e4971520dd78370c6d2188f",
	88:  "00a8adccb4fc3432283969ac47c6a50a16c5eea96a93a7dca2542542d8f6a478",
	89:  "8225382883fd2a9f875ce57752bab7424eb6c732e87161989c6e75ddb9da4c2a",
	90:  "e3c8a9d060b1ac0f51481bfddb5562159768d24d92777be7c60b20d720154a5c",
	91:  "453e4f5379b0544c3350efd0af1250c1095a3b0bf64261ffc8be0a65aada4643",
	92:  "9fe61cdf584af13583a95331504eec38588c6d6e3f5550707314091984d4ebb5",
	93:  "47a008587d8ac08328b1c7861a4fbad3701fd31765089e896f2033038b063d80",
	94:  "be943c53236337e0e6c43f439066ed1178a49c59c88f8511d3cddc0cf2ed6ccb",
	95:  "81074999463dd4843bd0cf00a56a8ce15fa2e1d022b37b7e47ce3dcffcede147",
	96:  "a75a3ba8f5b8b0f8edec157f9b87218d7fd932136d73460242b81f07549ef648",
	97:  "07f9b04bdefbc292278a5e296909878c556c400f68da70b592087a98fee476a1",
	98:  "ed61679385e26a5f27eab98a6d4452af6d8d2c4a4826baf1256ad7cb11a7db99",
	99:  "cbc1e3c64a5d9d97204fe91d5670f027196bb51313978b54d53ebe619f9945a9",
	100: "12c1dce7bd40cce20ad6a52047adafc52ac74fc204060793e32806a5bce92348",
	101: "cb3616e25f0e11c6260a1ede84299b5fa871610b4948c93672b4894d0b89e4e1",
	102: "6a38626c061cc191a7a64ef92d825d2fb7e0d8ff43e682f99962b7c4b57d5cc4",
	103: "5124a915d46180a3389002c7a65a15386f6cc2f1c1d3d2be7838974c88c784c8",
	104: "da5b1490f868ea84aff21e3a94464cc44432027d2e1184ac07f674cb89e7fc19",
	105: "3f199e47f9f0b0415aa3a957a2c3fb88e210295efee5d7309086a795ba9c1f30",
	106: "1d2177975498d30829eb94cb9fc1902e33a78ffc8180a33bf8f40b92bce9a22d",
	107: "138b442c78082197279726f35e3a23ba009b8b9190162c988040c13024588ec8",
	108: "c66fb30d39056b3247043f23e6749766b60baa37bd85c95c6a4b9d07662f4f07",
	109: "dba0ef136e8720764f6385de5650aafdb5286b18c5dd5d675061a003167cda53", // StageInsights removed
	110: "64dbdc1949e875094a61fe8514da306472737327c6e525dbe87907e2f4e37d38", // CallLayerHead.Micros removed
	111: "db399d4206bd1db17decd436f782b1730cbe7cb392eebc8b0d3d07cb393686a9", // FileFragment.Failures removed: failures are the manifest's failure table
	112: "da3c9f07232276889912c71bb6c62247edf304e5acfb1bd583a95a80654fb0cd", // callable values on top of the failure table
	113: "350be02fa830e3d14d686ff8c5b1ba76729764a917fed1452a5fd96d29d37aec", // the reach run's record; the call layer holds no liveness
	114: "2e3ebe710f5624e8b56cdbdf7bf8586c7d519f66d51a4172fd673339f9fef490", // OpOperator may be Overloadable (a conversion of an object operand)
	115: "bad42535cb405a8dbed69e43b5230d5b729819dd1593516a6a55f79bd5b024ee", // MethodShape ShapeTypeParams (a generic type's method: link's generic postings)
	116: "7243c7483da089e5747e2ef068d34ea8b6b82bc45e0e46d0acdaf3ad8f0a245b", // PassAbsent (an argument a call does not pass); AcrossLibrary.Read
	117: "17cb7506557962e10e113d17ecd148f2542b3ce25b220d5625ee3c153dece8ab", // signature trees (generic implementers by signature), TypeUnconstrained, Absent reach record, graph index retired
	118: "d06679bad97fbd94149c241fe2d99f29b9a0afba50b90fa5db8484c17be23489", // 117 merged with AcrossValueClasses: value numbers inside one function
	119: "d0d6d0cb5efb87216f60a484956e808df34c4959748b786f27b8535beb936f76", // HierarchyPostings.TypeKey: a virtual node's candidates carry their implementer types
	120: "840efeb743154b22dbd76df5a2247765e1f69b56c5380cff7d08238b9d7c8116", // untyped member calls: fallback basis name-arity, methods listed by name (DispatchCandidates.ByName), UnitInheritedMembers
	121: "964cbbb31a4942b8446c2f7f2046088308504245b50da9f11077fa18a4449e13", // 120 merged with the wiring run's record (WiringRecord)
	122: "48b663d9285212c95afc6c54b2694e9a82de5ac848f2c057bff7ae4bd861dd7b", // 121 merged with the similarity layer's record (SimilarityRecord: signature shape keys, classes, members, breaks)
	127: "29b85fc32817d59b348c64e7a9081479d988e90a61fd5838ca692de12a2cd5a0", // index-rebuild 122 merged with lang-final 126 (Rust and Solidity; lang-final's own 111-126 collide with the numbers above and are not recorded): Types.Bits 16 bits; visibility, state effects, data locations, overrides, storage slots and bases, using-for, virtual and abstract; modifier, getter, receive, fallback callables, event and error types; panic kinds and UnitRaiseUndoesWrites; OpDelegated, call-option forms, InputChain, assembly regions; DeclFlags 32 bits, nominal types, hierarchy Order, nominal node requests; OpImplicit on getter ops; ABI selector and topic attributes, SkipNotLanguageContent, ItemDelegate, upgrade attributes; UseScopeEarlier, JoinNest; BaseRequires, OpExpanded, DeclExpanded, AttributeMacro, PanicOverflowChecked; Syms.Overload and the link names' overload keys
	128: "ea53c25267c6c1347a02e0ce11375cfd4fd422c34a092acd760b67df795b4bf6", // the below run's record (BelowRecord: per call-layer node its key set and what below it is not known)
	129: "74c710f86ccb28c8b8f8c41dd15c815c4425d9f63d4bad5240388c60eb91ac2e", // AcrossLibrary.Base: a declared cell's base set below a load (catalogue endpoint depth)
	130: "c69e7ffa993f1877cb5d23baa71919baed11b7758b6b2ee5884397950535773e", // ObjFresh: a fresh library result is no object named before its call
	131: "ef01221df30a662920717ebefb90ffc4f284a064a83811ee899f7ca83fb447ba", // OpStorageEnd: a scope-end drop hands on what the storage holds, not the storage
	132: "c81713c4ced32b64d0c643da927e95c6df3b0ff94d98e6fa028925546bd1a268", // OpInstance: a Solidity contract's receiver is its one storage instance
	133: "3f1bd3b3a72941cf0dac8aeed66a2d80bcaaa37adbc0e2ab151fcd14ce809519", // OpInstance: this refers to the instance (a pointer); entering a member writes none of its storage
	134: "f422dc4d0939f7c11f94a78440b96ea6c945f9fe713a5d71d8c64a32c70bf3f4", // CallLayerNodes.CalleeOpen: a callable's calls with an open callee set
	136: "1c99a6ecfcc0db055de0c6c388fe3cb16adb5061b571c39a48bb6338de3ad311", // index-rebuild 134 merged with fix-publish-2 134-135 (BelowRecord.Read and Escapes, ReachRecord.Creations; fix-publish-2's own 134-135 collide with the number above and are not recorded)
	137: "32fe73159e44f67a650319b0b558e25970d4abf452a8c262d13b7ac412ea978e", // AcrossLibrary.Part, EffectOperands.Field and Method, the client effect roles, NetworkRecord (spec 7 S-7)
	138: "f760e4327d780005b8b11d53766729c7ec2fda351d6d6fa000fa06155ac76cc3", // WiringItemKind ItemCatch (an error element)
	// http-wrap's own 138 (NetworkRecord.SentFn/SentOp and UnmappedSentFn/UnmappedSentOp) was 4a1f80b4df466da0e4f0c22d09d7a086f6474bb56ac49b0b881ab228d1639fd5; it collides with the number above and is not recorded
	139: "c6b941a8e88d3569195c545ab2f042e3ce5a26f004e5418561d62a1ed3d1e77e", // merge of 138 ItemCatch and 138 NetworkRecord.SentFn/SentOp, UnmappedSentFn/UnmappedSentOp
	// lang-kit's own 137-139 (BaseDefines; ArgKeyword; AcrossWiring.HandlerOp) were 7ac70e74…, 58f80290…, fda1965e4cf4c0a2417d71c54e1c46d20d2bac52e5854a54ba15f30b3aae95e4; they collide with the numbers above and are not recorded
	140: "0fbf99efa2b4043bc315f9f3af83a2c1fa4e22c76b00d4f8035095b05dc7e938", // index-rebuild 139 merged with lang-kit 137-139 (BaseDefines, ArgKeyword, AcrossWiring.HandlerOp)
	// multi-repo's own 137 (ReasonProviderAmbiguous) was bbc9957bb3bd8cacafcca30fa3d9f2b20ac11500f5b8bb66d7b52fafcc56c10a; it collides with the number above and is not recorded
	141: "86d8226841cee3b14ee65a8abeba244f1d05eb3f945fd888462a825471e44f65", // 140 merged with multi-repo 137 (ReasonProviderAmbiguous)
	// agent-iface's own 140-141 (ScanExports.Flags ExportHoldsInPlace; Derived.Covers, never-returns RecoverAlways) were 303b1dca…, 1190a0e8…; they collide with the numbers above and are not recorded
	142: "015ac91bd6ba153f8d291c9d1ceebb81a40a4bfa6b0c8536f512d1b340343466", // 141 merged with agent-iface 140-141 (ExportHoldsInPlace, Derived.Covers)
	143: "c813031ceea602bea20da4d9a40f7e32c064552becfd15a130b20c05812d820c", // PredTable LenTrue, LenFalse: the least length each side of a length comparison leaves
	144: "500fd07ed984de5aef72de5ef46e3020ee8b0f8ba14a42e05c96ce30afc63c51", // AcrossWiring PathParam, HandlerParam, HandlerSlot, MethodPrefixed; WiringRecord Inst*: a wrapper's registration expanded at its calls
	// lib-summaries' own 143 (AggregatePortion.Inputs: input read rows, M65a: os.Args) was bf79837c…; it collides with the numbers above and is not recorded
	145: "71489ce7bdb4dede037630d13acb6ccf8663d542dc9c16b91ff68e30ac0e632e", // 144 merged with lib-summaries 143 (AggregatePortion.Inputs)
	146: "6afb58d457ee5b455ab6a2bc24040f512bbd9a79b67c64b330be3725a27ccbed", // AggregatePortion.Demand: the demand list (M65e-g)
	147: "9514a9d5055ac5c9d4fc594ce3b8659d9ea648aa942b0cc02d23d7c6f8d19b1e", // library slices: CodeOrigin, DeclBodyNotImported, ExportBodyNotImported, ExportLibrary, ReasonLibraryBodyNotImported, LibraryCallRecord
	148: "4e4bc253587ddf975d86e0a7215b39f39a58532683c38d2801506b3c34ed86e7", // advisories on library code: AdvisoryRecord, UnitRecord.NotImported
	149: "66036b230237ef10f0a4d4fb89582264fa0e8793dbdd100e27ad50aff0e0c5f4", // library summaries at the calls (/L5, M65y): LibraryCallRecord per callable, AdvisoryReach, ReasonStdUnruled
	150: "21e908c631c88b46d2590ededa674de2d7ceb80e94bf74006bfa83882aef6186", // EnumNames: the value names of every enum and bit set, which a generation stores and a reader maps stored numbers by
	// the open marker's own 150 (FallbackReads on NodePortion, DispatchCandidates.ByName removed, without EnumNames) was aa5ddcf0…; it collides with the number above and is not recorded
	151: "eaffa68ff6ed8bdc5e836acdcf68d0ef586669fa6b8650ffe5056b5b9e6623fb", // 150 with the open marker: a fallback node stores the value-posting keys its rule reads and no candidate (FallbackReads on NodePortion, DispatchCandidates.ByName removed)
	152: "fcb5132fc208e3c9ce375e0ddb08f9d6f8641459398e7e3f4f2f5bbd73ceeae8", // the scope a run reads the checkout under: FileScope, ScopeOrigin, ScopeRefusal; FileSkip scope-third-party, scope-build-output, scope-not-code; ReasonScopeNotRead
	153: "88a7171fac93a7e1c24c533796833e816a3e9161b56e8cc4e1cbc1a85c74bbe8", // OperatorIs: identity, which no protocol of an operand runs
	154: "25137b73706cc4540297e3c6ce1836e8e9b9faac31ed26dd980a4a10a5deb524", // UnitImportsStated: a fragment states every import the file makes (an older one's imports are not recorded)
	155: "cd500bb3c5e001cee62a2223bd0173ae2418b3cca8aa70438c7891c47b464063", // FileHeader.Access (DeclaredAccess): a fragment states its declarations' visibility, or that its language declares none; VisibilityModule and Visibilities.Scope; ReasonLanguageStatesNone
	156: "b05f1d649e672f0efe2ce0428d42aa68803676b001049acb321f2c1aa7f0f1cf", // FileHeader.Values (DeclaredValues): a fragment states the literal value of every variable and constant outside every callable (Decls.Value), or (zero) not recorded
	157: "c27cc6f82870915f43e9f77f3767de774c12da8fb03a25dfdeb9ff4e3dd60083", // TestShapes.Bodies (TestShapeBodies): a row per test-file callable and per callable the runner calls, counting the closures declared inside it, or (zero) own body only, not recorded
	158: "77387665b3a03992fd9732d23e26cd462a4bbbfc8ce3f9f91da035162ded80ad", // 157 with FileHeader.Signatures (DeclaredSignatures): doc comments, parameter defaults (DeclDefault, Decls.Value), parameters no position binds (DeclSignatureOnly; ParamKeywordOnly, ParamKeywordRest) and keyword arguments' names (CallArgs.Name)
	159: "0d067745f37dfda8b3c52847b6cb2827d94106767ed4ef0bebdad6ae8ffb9747", // 158 with FileRoles: the path-convention file roles
	160: "f57ad57113cf89c0114ecb304fd64d1ef5f1f05cc517aefa55e1828d8f5e1245", // 159 with SkipMinified: minified or bundled code is library code
	161: "2452b9354fd975d144e9f012f6e67fd1248f3b5652e8cbb8bd5aad27e032c5c9", // 160 with Body.Expansions, FileHeader.Expansions and SymAttribute: what a macro wrote, an element's attribute
	162: "7a17cab923771c152e44eb46779a3d8546d8067944f9a8c26a90364ccc47ebe6", // 161 with Modules.LangVersion, Toolchain and ModuleLangRecorded: a module's declared language version (Go's go and toolchain directives, G66)
	163: "f15dd1dddd3669c9062c3538b3e520a76786e006411233836826fd4e1eb2f3ad", // 162 with AcrossFacts.Access (EffectAccess, AccessBasis): a Store or File call's direction, read or write (G100)
	164: "30231f562a945240ff92de6c014bb6d4db1d5b9c79f06fe21a5ecaffcdff5889", // 163 with CloserRecord, CloserHead: the closer run, per channel send whether a close of its channel is reachable
	165: "11febc070466445d8a16069c375914bfa4bf5e79745c575bc62af6a77ae825f9", // 164 with FileRoleUtility, FileRoleValidator: the utility and validator path conventions
	166: "c80f4a71b0244c584327c60d99c28fb1001d5e7043359a70c30f1eef77874e19", // 165 with AcrossFacts.CalleePanics: the library calls whose callee's rule states it may panic
	167: "46fcc50b658a57386e1a1d4385126523855855ba9406c0c92eabec9f19ab95c5", // 166 with AcrossFacts.Events (the concurrency events of ops), the sync record in place of the closer record (objects, held locks), ReasonInstanceNotDecided
	168: "0e80f844d17da83c3a48fe11b357e5b4dc5858f0e57bd1eefdd827ea08ca3c3e", // 167 with AcrossLibrary.When (the stored timing of a library callback: CallbackWhen) and LabelBlocking
	169: "a1a3cf76d1797d5a6ca0f23f0f698d12d8847afb4d3f926c176f52ddadea0830", // a layout of the model-s2b2 branch only (168 with ReachRecord.SiteClosed), never merged; 172 is it on 171: (per indirect call, whether its callee set is closed S2b2)
	170: "487a22f50cbdf8b40b18f9eabf5e1caa8659acb9eabdcc101672322a6131cba6", // 168 with EdgeTConstructs and ReachRecord.Dispatch, DispatchWhy (CandidateReach): which types code makes, each dispatch candidate live, test-only or undecided
	171: "abf9c3ce14c5f637dbb172b003a5935c86f548ad1c6938f332b97150feeb8f08", // 170 with AcrossHead.Work 64 bits wide: a group's work budget derives from the claim, and an unresolved group's records hold the charge it stopped at
	172: "3ae47c2c2f39b5757eb671b8c9887c1cd5b277212e4a1ad7567abfb4f906ba90", // 171 with ReachRecord.SiteClosed (per indirect call, whether its callee set is closed S2b2)
	173: "b5929c60d0f79053a516c0ba7b1b21e231284ca1af425567cb8d51b877636c8f", // 172 with SameOwned (an access of an object the lock's owner reaches through a member path; TagKeys.Default and TagKeys.Role, and Tags.Value a default's whole value; LibraryFlags in 16 bits with LibFieldFrom; NetworkRecord.Payload)
	174: "d2461f00d32e4af4ecd1d010ccab2577124e05d8ebe088370f6cbb72043f6a33", // 172 with DeclGeneratedAccess: a field code the index does not have may read and write (a Rust derive not expanded into bodies)
	175: "1603be0fa629f706ae2443a9f27d16328793f51727f5e56774d9781347566c36", // 173 and 174 merged: S4's SameOwned, defaults, LibFieldFrom and NetworkRecord.Payload with DeclGeneratedAccess
	176: "1e3083336b53f7c587a128c28273e2f18a42c9c2437f99779a730ae7053303bb", // 175 with DeclNominalMembers: a class whose fields are reached only by declaration (a Solidity contract's storage: its accessor sets are not open for its shape)
	177: "a8a4f310adafc2047eeadb2a1953fdefd900498041b0ac609b2ed9ad3a0ac2d1", // 176 with AcrossEvents.Below (an event on what its operand points at: a guard's drop gives back the guard's lock), merged with DeclNominalMembers
	178: "005f55a57c00300bb28115b1cbd308d9e61b4ab65d1b4ec7b43570fe65c1a09f", // 177 with EffectHandlerName, EffectHandlerPath and MatchName: a registration's default name, an invocation by name matched to it
	179: "336a6b5a718357e20e783e817ca0b3746f28a31077aba6a1e6195dbda3121d87", // 178 without NodePortion.LibraryHops: derive across applies a dispatch node's library candidates' rules at the call
	180: "b10c5d7adcb650165993dde95c588f3108f80b4845025813277b1c75a7c1ca02", // SurfaceMethodsSealed: an interface whose methods only the repository declares has closed dispatch nodes
	181: "5fb463a877cfea80303a20abb7d4c8e1b10c00f6c94e46d595ca6d39feaa2ac9", // 180 with DeclNamedUnseen: a field code the index does not resolve may name (a C++ aggregate's field a template's dependent access names)
	182: "133d3f2211d6f5c3a3f4973395216fee47de17b052d260cc6ec9ba085724f598", // 181 with EffectFormatBraces (a format string in std::fmt's syntax: Rust's format! keeps its format literal) and TypeExact (a type no other type is a subtype of: a Rust struct, enum or union)
	183: "3ff5faf1011ecc0c62c66e97ae4f25b071fb7ae143eddc5445495811b0d80780", // 182 with LibPartElem, LibPartKey, LibThis, LibAccumulated and LibAwaited: a callback's result into a part of its target, its receiver, a fold's accumulator, an awaited result
	184: "022072fdd9ab977e05ffad56d390cc715895e01e6de4c5f7389925a8884524e2", // 183 with EffectCallablePath (an invocation naming a function by its import path: RQ's enqueue("module.fn")) and EffectTopicPrefix (a registration receiving every name its pattern is a prefix of: asynq's ServeMux)
	185: "5401c58d7b7ec4efcee8ab2815360dfa5ccfabe792aa15f729bb0cedfd86b8a0", // 184 with RecoverCoverTyped and RecoverCovers.Filters, FilterTypes (a handler stopping a raise by its class) and BelowRecord's Typed rows (the below run's decision of them)
	186: "455e6e05b10e6eb9871768aa98226bb18d8263bda1a6fc85a38504649887dc87", // 185 with TypeNoMethods (a named type with no method on it or a pointer to it: no library calls one of a value of it)
	187: "455e6e05b10e6eb9871768aa98226bb18d8263bda1a6fc85a38504649887dc87", // 186's shape; the network record's OpenDispatch unmapped and payload rows (an invocation whose name a registration the program does not state may receive), and TS published names of an export = class's members
	188: "cf32107035ff7fd49e5e61c43864f5c53d7f3a6b1e45c42af2898139ad781d5c", // 187 with ScanRefs.SuperPkg and SuperType: the bases a unit's super calls resolve through, whose method sets' declaring packages link touches
	189: "0c20146766b10bae0b86b571fbd0236ab30e289b3d9419ef0cb29e6b6e41ffbc", // 188 with AcrossPrev.Order (a Prev row that only orders its op: a write's position among other code, the other flavour's node of its key)
	190: "a113b3dcd197c5ae27ffaae31f8ec500ee1b4a98f72e4082810dcf282241a69a", // 189 with ObjCopied (an aggregate only copied out: its own cells stay this function's); BelowRecord's Kept, Held and Fresh (the callee escape summary) are store layout (FormatVersion 153)
	191: "383014e8dd719b4a28ed86d7bef45ab0c12bf9743ace8bf9d0f379c86af041f9", // 190 with ScanMethodSets.BasePkg and BaseName; a nil handler's Serve wires the process-wide router (Wiring.NilServesDefault), ScanRefs.MemberPkg/MemberType/MemberName in place of SuperPkg/SuperType and a class's extends base (members resolved through a type's method set, read transitively), a closure's capture parent found by its creation, Python appends' element values
	192: "13ae8b799513d4f6cf1127f1e395d2f0bf0e41c08d5de0336987c2cd8f454c5e", // 191 with AttributeExport (a declaration's ES export names) and the link scan's ExportNames: Next.js file routes, module namespace registrations
	193: "9eccc879bb9b68b59993b21dcae4e1e3dd92fad9b8678de7537546d2273aa8e6", // 192 with SymModule and AcrossWiring.HandlerGlobal: a module object, and a handler that is a module's global (Django's include)
	194: "42b825e593bb60406c98ceff339f02ec023a062cc20916c19434c7ea4192150b", // 193 with BelowRecord's Runs (the run summary: how a repository function runs the function values it is handed after it returns)
	195: "2b16ebf7c27f2d0d35eec658ace0928543b589ee77ceb7209c8105688127e6fa", // 194 with TypeSurface.ByName (a surface typing no receiver of a member call on a value of no established type: Python's classes' method sets) and an EdgeKCallback row's CallbackChainOpen Sub (a method a names filter selects: Django's class views)
	196: "c9b9210724dd67b4eb4ac6530769440c8e061a0eb311eef63abfd4a17ee1f576", // 195 with FileFragment.Schema (persisted schema steps), PersistRecord with UseAt, EffectStatementRows, EffectTransaction, the query-builder roles (EffectBuild*, EffectKey*), EffectStore and EffectFields
	197: "c9b9210724dd67b4eb4ac6530769440c8e061a0eb311eef63abfd4a17ee1f576", // 196's shape; library rows into and from the elements or keys of a value (model.PartStore, PassElement/PassKey value rows: push, Promise.resolve, a Map's delete)
	198: "c9b9210724dd67b4eb4ac6530769440c8e061a0eb311eef63abfd4a17ee1f576", // 197's shape; a Python coroutine function is lazy (DeclGenerator) and its call typed a function of no parameters, a call of an element or a call result is a call through a function value, a typed module variable's reads carry its type, setattr and __dict__ stores
	199: "c9b9210724dd67b4eb4ac6530769440c8e061a0eb311eef63abfd4a17ee1f576", // 198's shape; a range over a channel's element is a VChanRecv row's receive, a step of a range over a function is other code in derive across's memory, a channel's elements are a part (send stores, receive loads), a local's channel identity, an iterator's state at a yield call passes to the loop body
	200: "c9b9210724dd67b4eb4ac6530769440c8e061a0eb311eef63abfd4a17ee1f576", // 199's shape; a C/C++ class result returned by value is a value (TypeNoNil) and any by-value result is fresh in derive across; numeric literal tables decided private before the first solve
	201: "22bbe001764b53fad302fbf7c1df83c49fc52c2707327add1bd4f003cd2a7144", // 200 with UnitSemantics widened to 16 bits, UnitIndexedMaps (a map's entries stored and read as its elements: the kit languages' dicts) and UnitEventLoop, and LibQueued (a later invocation queued on the caller's event loop)
	202: "1f524d30b7ac7607e6357136dea088ed215b1ac7e437b406ccef1048e01c9d6d", // 201 with SyncRecord's Queue and Point columns (where a callback queued on the event loop may run: the running task's suspensions past the scheduling function's callers)
	203: "8fd1d368abf995dc9650c911ce9103eaaf7c5d1e2ae167c2ccb1246d2125c188", // 202 with AcrossLibrary.Member and Invoked (a callback whose function is a member of its operand: options.queryFn), LibDisposer (a callback's result the library invokes later: an effect's cleanup), LibraryFlags in 32 bits and LibRejection (a row naming the catalogue's rejection cell: a result made rejected settles to no value); model.PartStore holds a declared cell below a result (a promise's rejection cell, a child context's cancellation), an await of a promise reads its rejection cell
	204: "8e9c8c97e5c34fae320426bf746f0c9d49565b8b5d36c05fd29b9457e2404132", // 203 with LibRaised (what a function a library call invokes raises: out of the call, or into the destination its rule names); fmt's Sprint, Sprintf and Errorf catch their operands' method panics (no unwind row); every callable node placed
	205: "9d9f93047e1708ee2a52d9cfa0c8934a5dc642817f11c484bc9b577ad8d19ce8", // 204 with EndIndex, PassIndex, PassElemElement and PassElemKey (a part of a part, one level at a time through the index object a library call makes), AcrossLibrary.Member also on a row reading or writing a part of a member (the member loaded first: a response's headers, an element's props), the call-site state passes (PassSiteState, PassSiteSetter, PassSiteGetter, PassSiteHook, PassSiteAction), ItemProvide, ItemInject, KeyedForm and AcrossWiring.KeyOp, KeySlot, Keyed and Source (keyed wiring, a decorated parameter's request value), UseScopeDecorated, and AcrossLibrary.Held (what a library-invoked callable's parameter receives below an operand)
	206: "f1ee7be9598aaf44017612133785886e051f8749c91bdf514327e93fbd4daf4c", // 205 with BelowRecord's channel alias columns (a declaration's channel elements closed only when every send and receive through a copy is known, ChanSends) and value call columns (the below run closes the callee sets of calls through a function value: a fixed point of the callee query over its own record); a store through a pointer defines the part variables it covers, the pointee-part and field-store variables of them among; the escape summary's Kept follows a method value the function runs; the callee query follows memory by origins' rules (the stored below and wiring records' callee and router sets)
	207: "bf21e4b15fa9e6bf6720d000e6a8b23e105d3eefbc6f8e9815c5dd7f770f0b16", // 206 with ItemPrefix (a router's own prefix: setGlobalPrefix); a module const read is its initialiser (ReadOnly)
	208: "bf21e4b15fa9e6bf6720d000e6a8b23e105d3eefbc6f8e9815c5dd7f770f0b16", // 207's shape; C and C++ classes held by value (TypeNoNil: a local is the object's storage, receivers and references are addresses, constructors build in place, construction rows of an in-place construction), a C/C++ initialiser list setting every field marks its construction OpAllSet, a class object a lambda captures by copy (or by an init-capture) is a copy taken where the closure is made, and a package variable's field reads in other functions read its writers
	209: "207c6f0f3c385191ff00306e21fbb9cc259bbc1cc892d67e9800f7f42982dbcd", // 208 with BelowRecord.ReadAny (the read-below set over every call below a node, bound or not: what a call none of whose operands hands a cell on may read) and BelowWritesShared (a write of a shared variable at or below the node: a call reading a cell no declaration key names is decided by it); the callee query carries member paths through caller bindings and read objects, so the stored below record's closed callee sets of calls through a function value grow
	210: "7a4ef4cd9109d2da978af13b12477d236d72f712d2202bb772bb034daac080a3", // 209 with NetworkPayloads.Written and a setter writing memory (AcrossLibrary.SetterIntoMemory, SetterWrite: a promise executor's resolve and reject), AcrossWiring.Owner and Listed (the class a router is made from, the module listing a controller), SymImported (a global read through an import binding); an await of a promise reads its fulfilled value (its elements) besides its rejection cell, an await of a value typed a promise and not decided one is a gap (UncheckedType); a call through a declared library type on a value the library made is no gap, its rule applied exactly
	211: "7a4ef4cd9109d2da978af13b12477d236d72f712d2202bb772bb034daac080a3", // 210's shape; a library call making a promise its rule states no fulfilled value of, whose declared type is Promise<T> of a value, puts the value the library makes in the promise's elements (a PassIndex row: fetch's Response)
	212: "5481061b758d2d6d9486c89b4d54ba4af9729c068a40f395fd382d82bb8fc674", // 211 with ScanRefs.OperandCalleePkg, OperandCalleeRecv, OperandCalleeName, OperandPkg and OperandType (the named types of other packages a unit's calls hand their callees): a link unit's touches hold the packages declaring the methods catalogue rules of its callees run on those operands
	213: "36d59287053550b1b1c623e11d3d3396886049a3a728f24f0d10583e810b9b37", // 212 with DeclSynthetic (a callable the language declares for code the program does not write as a callable: a Solidity contract's default constructor and <init>, which now also states every uninitialised state variable's zero)
	214: "ab9e77e1eb2d82c12f2c12e081b893c66b6116c4e0c06ef94ddd00efe0c9d143", // 213 with ScanMethodSets.ByType (a scan's type rows in (package, name) order: a link unit finds a type's method set by search, never by reading every row) and the derived per-body facts the load walked bodies for: InLoops, Cleanup, CleanupOpen, BeforeDefer (spec 8 §10)
	215: "2144d70afac193124b159950902c1257fd8190d06f99ec81c319ada4df641e56", // 214 with the derived per-body Receiver (the ops whose value is the body's own receiver: its Receiver Param and the Uses it exactly defines) and Exit (the guard rows and calls every normal exit runs past, spec 8 §11); with AcrossFacts.Paths (each field access's root value and field names); with 214 with ReasonClosureParentNotDecided (link/capture.go: a capture whose closure's making body is not decided is an Open capture row, never a guessed parent's variable); with 214 with PredTable.Merge: the short-circuit Merge a predicate row states, a branch's condition or not
	216: "f487253722800a885c8047ba45e5bd19fa82759f72ee9d25555e703aa2ddf193", // 215 with none:"index" on every plain uint32 column whose none is NoIndex: absent where a layout does not store it, it reads NoIndex, never row 0; with the derived per-body Receiver (the ops whose value is the body's own receiver: its Receiver Param and the Uses it exactly defines) Also AcrossValueClasses' use identities (Uses, UseClass, UseRep).; with the predicate rows' checked field reads (PredTable.Read), the derived per-body Receiver (the ops whose value is the body's own receiver: its Receiver Param and the Uses it exactly defines); with UnitStorageInPlace; with AcrossAccessPaths.Key (element steps)
	217: "6d54f2565c7876b8f813eb3ec331e5b5221302b63a0e7b11e679d8d9d34c2969", // 216 with BelowRecord's key sets stored as the condensation they are unions over: per component its own keys and the components it calls (Below, BelowComp, ReadBelow, ReadBelowComp, ReadAnyOwn in place of ReadAny), never flattened
	218: "ccf457e277a925c33ddacbe739f717d38aae267c476195d4f866d531426cccbb", // 217 with AcrossFacts.NoUnwind: the operands whose code, when it runs, raises nothing into the function
	219: "da077dfb733aed9b9e69eb466006ac59d08527735d2d6bd6d23cb074b58b9750", // 218 with BelowRecord's def-use edges of the other-code chains (Skip*, Spawn*)
	220: "772034a8a8d064467e700efaee983c928283ff539ff5d43473ee400f11ff4561", // 219 with WiringRecord's Wrap, Chain and Full columns: a route's wrapped-by rows, chain facts and full paths, computed once by the wiring run
	221: "4757a73f1b2847c52af94d5dc9ebeb8996351baaa39630629b38459e416399ad", // LocalFlags gains LocalConfined
	222: "a1080dd47981ce6ccfb53f5a18294e58eea36287663df499d8ccef953c75bd39", // 221 with LabelRejectionHandler and EffectLabelOpen: a listener registration's label decided by the literal event name it is
	223: "1ae8dd574c9acadb50f153be1b427c7971d1966c8759792e496403cec28adbfe", // 222 with the Lacks reason on the wiring, sync, network and persisted-data heads: the input record a run was made without
	224: "8f2eefc4e49f8c5e7465967f3b5427a68704183951e4779f46618db0cfdf13da", // 223 with Body.Discards and FileHeader.Discards: the values a Go program assigns to the blank identifier
	225: "886c436a834f28dbc2f80eaefdfab3f48b568e7c9f3482d23ab9105a0fa737d5", // 224 with ValueFlowRecord and ValueSiteKind: the generation's value flow
	226: "a3fecdc63b348d2bafdee1816e5c98635d0e4fb7018512a74c3823e6b753db71", // 225 with ValueSiteInvoked: a library call that invokes a value it is handed
	227: "e92c846ac8bda839aff7624adc59c88177b6dba7f56bdc45797a4b6eee76c929", // 226 with ValueFlowRecord.SitePerDecl: a call reading a field's per-declaration place (fields per object)
	228: "b3141e5c13be395ea01ceddb8b68ce76ba3205e715210d114fea30708ca6e8dc", // 227 with ValueFlowRecord.ChanEsc* (the channels outside code may hold) and close sites
	229: "bc13fec154632ad1c02c22d7a1884dda1422901c48fb5e2d5b990253d09a4105", // 228 with NilDeref on Convert and Operator: a conversion or operator reading through a null reference (Java's unboxing, an array's length); Decls.Match and SymNominal: the override slot a Java method fills, stated by the language
	230: "8acf2cccffb4e5bb0f02a5034a28b127d61b32786e7c1f16e391c82322991e0c", // 229 with TypeNoMembers (a named type whose values are one cell: a named string or number, an enumeration): a field of such a type has its own memory variable, as a field of the underlying type has
	231: "e3eeca254e268aab168d2f70ea7cb33c1543085fe1220ee77fa7491eb854ff20", // 230 with EffectColumn: the destinations a call writes a row's output columns through, by position (EffectColumn alone, without TypeNoMembers, was written as 230 too: 866509845c26c95560ad22e817c19a22541eb459b4921581ba87319c2bded752)
	232: "28c877ecee0cccbca514fe16af9b9c5e111c5f949638b702a91354b25f18ab39", // 231 with TypeEscapes.Unseen, Written and Stored, AuxUnseen, AuxWholeStored, ExportStoresTypeParam and ExportSetByMaker (export flags of 32 bits): the types whose fields an unresolved call or a generic callable may write
	233: "3751566e43efccc020772456bcf25d9e1c67d2bc03cc312234485f3779283653", // 232 with TypeEscapes.Stored a reason, AuxTypeArg, UnitSettableStated, and ExportNotSetOutside in place of ExportSetByMaker
	234: "3751566e43efccc020772456bcf25d9e1c67d2bc03cc312234485f3779283653", // 233 with Origins.Before and Returns.Before decided by the uses that cannot give an object away (derive/across/uses.go)
	235: "80105291b942df8604cb6e9d162beace843ce377732be7799877009098559432", // 229 with ValueWithheld: a data entry whose document kind declares its contents secret says that it is set, never its text
	237: "ec5bc218d27ebe27bf5fa3839b5a87bac81be8f49dd003e48d68e7ae796da4c3", // SymFlags.SymStatic: the member a language chose by a static type without subtypes; a call of it in an older index is a dispatch
	239: "36792aa7f6bc76773ef91b67e6aa5284f6c10b86ae2405caf7fd6ea3bb62ada2", // 237 with ValueWithheld (235) and the library facts "result is not nil" of the result contracts (catalog.NeverNil): a call without one in an older index is not one that may return nil
	240: "971cfc9ca9248afc75dcecd35e70217d753c31dc4531f6a305d4aee6dbdeb497", // 239 with UnitPlainKeys (a language in which selecting an element by a key runs no code of the program): Go and Solidity state it
	245: "971cfc9ca9248afc75dcecd35e70217d753c31dc4531f6a305d4aee6dbdeb497", // 240 with another catalogue package id: rust-asyncrt is 332, and 331 is pflag. An index of 240 states 331 for rust-asyncrt. ExposureVersion: every index of this number or a later one has the Origins.Before and Returns.Before of 234
	246: "971cfc9ca9248afc75dcecd35e70217d753c31dc4531f6a305d4aee6dbdeb497", // 245 with other stored answers, no other layout: an import of Python names a package of the checkout found from any folder above it, and is open where the package stands elsewhere and no project states that; an overload of Java that the call cannot reach is not its callee; a Solidity struct containing itself, and a Rust constant that several impls state, are open; an operator of Rust whose right operand's type may implement it is open
	248: "133d16f6f885e8440e328c63827a1dcc4b7db45cbcad156893357c73b67af209", // 246 with the roles KeyRun… and ValueDefault: a data entry says how the program of its scope is run, and a value the file does not state is marked as the tool's documented one
	252: "538094a7a78ab313fb0e53e1b606b5e93a35ba30e28d0d2c37f5c9da4f3a0803", // 248 with the effect roles EffectExpected and EffectClaim…: an assertion call says what it claims of which operand, and what it compares it with
	254: "d764a79b1fa0ab208fd1998c2cc944d63339335893b247c2bfdc798995003775", // 252 with the key roles KeyRunMount, KeyMakes, KeyMayMake and KeyBrings, CellImage and StartRecord: the functions a program's command starts
	255: "d764a79b1fa0ab208fd1998c2cc944d63339335893b247c2bfdc798995003775", // 254 with other stored answers of Python, no other layout: a value a class body gives an attribute is a value of that field, read through the class or an object of it, which a callable of the class (<values>) gives a new object, and making a dataclass stores its arguments in its fields; 247 was a build of this that no main has
	256: "df5ec2fa9afafd7f6c66b46ab1be2b43448f7ab1d043fe4d835b1074a6c7e960", // 255 with the rows of a makefile (DataScopeTarget, KeyTarget, KeyNeeds, KeyRecipe, CellMake), a build step that runs its targets (KeyRunsTarget) and StartHead.Rules
	257: "8115200e80919213b3794db2226f1231bae244979ed13bcf9c7fc22785dd1d62", // 256 with the services a host runs: ScopeChanges and the key roles KeyRunRestartWait, KeyRunStartsMax, KeyRunStartsWindow and KeyRunLimit; a data file's skipped lines are syntax gaps. An older index holds no unit file
	258: "aea538a42c2256b21ba083ef88bb387363b745c39c6eea9f1147b241a55d688e", // 257 with Profile and the enums of its rows: what a language does where languages differ, declared by its package; an older index states none
	259: "c90e6a4617d0ac9606690064df838081e64fb19df079f114e4ab33aa03c1269f", // 258 with what tools record of deployed contracts (DataScopeChain, DataScopeDeployed, the KeyDeployed roles, CellAccount), how a module is built (BuildSettings, CompiledWith), its scripts, outputs and package manager settings, the processes of a Procfile and the commands no program runs (CommandStarts), ItemNamedCode, DeclaredAbstracts and UnresolvedInherited; a link unit records the published names it looks up
	260: "67c66d80d0308851c9ea58f89eeee701d167cc55562bb5a11f7b4890e1ea688b", // 259 with when and how the steps of a workflow run (the key roles KeyRunEvent to KeyRunVaries, CommandStarts.Scope and In, DataScopeAction), the operands that limit how long a call waits (the effect roles EffectWait to EffectLimitNone), the settings of a Cargo profile and whether the builds of a package check overflow (BuildSettingOverflowChecks, DebugAssertions, Panic, PackageBuilds), the names libraries publish their declarations under (LinkPublished), and the commands of shell scripts (DataScopeScript, whose name is the shell the first line names with the options it gives it)
	261: "83e8c15464f92e7383d481f041d085c0213d2f09cb4780ffc47ac056d489f7e8", // 260 with the calls of chains, containers and tests that commands make and the settings they change in files, what the steps of a workflow use and publish and the secrets they hold, the commands no program is followed through (StartUnfollowed), what the commands of Cargo and of Solana build and run, what a library callee asks before it returns or invokes an input, and what it decides or stores that no condition tells (LibrarySummaryConditions, LibrarySummaryValues), the library functions a repository's types give code outside (LibraryEntries), what an assertion of a test states about its values (EffectClaimApproximately, EffectTolerance), and what lifts, scales or delays the limit of a wait
	264: "773a36fc37fd6cf9d5fc0a150c184e192fe243e5be8822b7963347b325105810", // 261 with the values of environment files not stored, only that they are stated and the names they refer to (ValueWithheld with Refs), and which files are examples (ScopeExample)
	265: "e8c45c65170987d080f6c4ec2297dd1fed10dca7d10a5ee276bfb52056026fda", // 264 with ArgBaseConstructor and CallArgs.Base and Param: for which base's constructor, and which of its parameters, each argument is written; and with LibrarySummaryStores and LibrarySummaryConditions.Store: what a library function writes, to which place, and what it asks before
	266: "b9ff7c837497d11dc15523294fbd5c9e11def8b39be3db7b77e81312895c19ab", // 265 with the commands of package scripts and make targets that a program runs beside those none does, and which program (CommandRuns, CommandRunPlaces), of which an older index holds the second alone; what is not followed holds the commands make runs for what they print, of which an older index said nothing (StartUnfollowed), and the calls of make in a workflow's steps, go run and a build of all packages are followed to what they start, which an older index has as gaps
	267: "236ad4b6d3e45ae83f475d0b45ac55ddcbd3fe57a61234d1a6339f389097ce66", // 266 with what a library states of when a write is on the disk (the effect roles EffectSyncOption to EffectNoSyncOption)
	268: "a1ae4122a436954911756e5e40ebb7479d22c1f7646d3596da9fa052e916094e", // 267 with AcrossWiring.PathParts: the path of a registration put together of parts of which some are constant
	269: "a336715396904aba5148f7adb0ba5816ffcd9f1067a1f5b3e6ddd29446b9f1e5", // 268 with the effect role EffectDocuments: what a call does to the documents of a store reached through its client
	270: "d526b4a0dc5f63532b734730e02b0323f7d3b910801b035d92d2cb2a433af795", // 269 with the use scopes UseScopeUnread, UseScopeHere and UseScopeParams
	271: "1fd731f158e48264df45f74be6470f770dceccf23582c2ee2ff1b08d798e22f6", // 270 with the effect role EffectCommandLine: a text that a shell reads
	274: "1fd731f158e48264df45f74be6470f770dceccf23582c2ee2ff1b08d798e22f6", // 271 in which a C array of char is a reference to its storage and C's functions for files, programs and the network have effects; 272 and 273 were never written
	275: "1fb8dc1979f53a3e75ea1ee15c99eb9462eb9d84cce4cbe3e559f1ff652989f6", // 274 with the flag MixesIn, the base kind Prepends and the hierarchy row Before: a base whose members stand before the type's own
	277: "f6063d4f7199278436b67b85d9d2e6428958972d97ad4e8046792be21c228686", // 275 with what runs in front of a route, a library's too, and whether it refuses: WiringRecord.Front and FrontRefuses; 276 is another branch's
	281: "f6063d4f7199278436b67b85d9d2e6428958972d97ad4e8046792be21c228686", // 277 with the meaning of a fact changed: an exported function that a library calls too has the library's reason for its open caller set, and a pattern of Ruby has the flags written after it; 278 to 280 are other branches'
	288: "32490bd2cb198924e981fa5adffc6598bfa3d3c5e847e4d52da2d620abbd763d", // 281 with the effect roles EffectCode, a text that is run as a program, and EffectModule, what a loader loads, and with what Java's annotations and library classes state: routes, listeners and security rules of Spring; 282 to 287 are other branches'
	294: "0b2a44a47c64d9f2edba0496245bf9a77a40d5b9db26b73b41e139a6e4e47034", // 288 with the effect role EffectQueryPart: a piece of a query's text that a builder puts into it; 289 to 293 are other branches'
	296: "0b2a44a47c64d9f2edba0496245bf9a77a40d5b9db26b73b41e139a6e4e47034", // 294 with more facts of the same form: the parts of a request and what reads them by name (Django, Ruby), and a module's call of what its endpoints have; the numbers between are other branches'
	297: "32490bd2cb198924e981fa5adffc6598bfa3d3c5e847e4d52da2d620abbd763d", // 288, its shape unchanged, with a call of the language's own library read at another version of its line closed and marked (AuxVersionAssumed), with no rule too; 289 to 296 are other branches'
	298: "0b2a44a47c64d9f2edba0496245bf9a77a40d5b9db26b73b41e139a6e4e47034", // 288 in which the place of a key among others (key_path) has its value: it was withheld for the word KEY; 289 to 297 are other branches'
	299: "0d0b66280b1af0dfd09c5c1f8dee0087ac6b3767fa7db2fd9a22aa14ba1471ae", // 296 with the flag LibFieldBoth: a library row whose value is the member of its source that has the name of the member written; and a field of unknown type is of the cell that another access of it knows
	302: "0d0b66280b1af0dfd09c5c1f8dee0087ac6b3767fa7db2fd9a22aa14ba1471ae", // 299 in which a Java repository's query methods have the body their library gives them, a store call with its statement, and so has a call of the library's own methods on one
	303: "0d0b66280b1af0dfd09c5c1f8dee0087ac6b3767fa7db2fd9a22aa14ba1471ae", // 299 with more facts of the same form: the columns that a record's attributes set before a save, and the key an association is read by (Ruby)
	305: "0b2a44a47c64d9f2edba0496245bf9a77a40d5b9db26b73b41e139a6e4e47034", // 298 with the meaning of a fact changed: a call of a static method of TypeScript has the method as its callee; before, the method had no such caller and said that this is all
	306: "082a4ccdf38f16766e78614194c2626c78495de39b857c70b1ed17ace8915a89", // 298 with Profile.VariableAddress (whether a value can be the address of a variable), and AcrossWiring.PathParts names the variables in it (DynamicRef); 299 to 305 are other branches'
	307: "0b2a44a47c64d9f2edba0496245bf9a77a40d5b9db26b73b41e139a6e4e47034", // 298, its shape unchanged, with the members that a file's declare module adds to an interface of another module named on their declaration wherever the interface is; 299 to 306 are other branches'
	308: "082a4ccdf38f16766e78614194c2626c78495de39b857c70b1ed17ace8915a89", // 306 with the meaning of a fact changed: a function in front of a route refuses by a check in a function of its own that a variable holds (FrontRefuses), and by what the function that makes it returns; 307 is another branch's
	309: "2be23b42505e6feda6416a93461f2f09478022bcfae6aa3f8765f0cddb469653", // 306 with Body.InterfaceTurns and UnitTurnsStated: the interfaces whose values a body makes another interface's; 307 and 308 are other branches'
	311: "2be23b42505e6feda6416a93461f2f09478022bcfae6aa3f8765f0cddb469653", // 309 with what Ruby states: the class of an association's record as a receiver, calls on self in an application without a gap, the query methods in a chain, a scope as a method of its model; 310 is another branch's
	312: "082a4ccdf38f16766e78614194c2626c78495de39b857c70b1ed17ace8915a89", // 306's shape: what a module loaded in place gives (import(), require in TypeScript) is its exports; 307 to 311 are other branches'
	314: "a1df2b460fc46b0a656e5a6b6556a13f1c2d720e8a31061af48eb188b28bd833", // 311 with what a table's checks say of its fields (ConstraintKindFilled, ExactlyOne, AtLeastOne, AtMostOne, AllOrNone), a constraint's condition and place; the numbers between are other branches'
	316: "2be23b42505e6feda6416a93461f2f09478022bcfae6aa3f8765f0cddb469653", // 311, its shape unchanged, with 308 and 307: the members that a file's declare module adds to an interface of another module; 312 to 315 are other branches'
	317: "2be23b42505e6feda6416a93461f2f09478022bcfae6aa3f8765f0cddb469653", // 316, its shape unchanged, with 312: what a module loaded in place gives
	318: "ee83fc5ea5f3b66e91e64a1acd6483244e48d6196a19a540385053304692c7fd", // 311 with Body.Prints, UnitPrintsStated and ReasonPrintedValue: what a call that prints or encodes runs of the values it is given; 312 to 317 are other branches'
	320: "2be23b42505e6feda6416a93461f2f09478022bcfae6aa3f8765f0cddb469653", // 316, its shape unchanged, with other stored answers: a member that an object literal writes under the name of the type stated for it is found in that literal by a read that knows no type; 317 to 319 are other branches'
	321: "e11757b820283c29c9ddd87d05e70049bb2dca293e01f810faa2a8a56c469e74", // 318 with Profile.Subtypes (how a type comes to stand for another); 319 and 320 are other branches'
	323: "f67a200ab97ea8af2d9fcb3d895ca216ff1d743d530c96b890e3cebdee72b236", // 317 with DeclLibraryCalls and DeclLanguageCalls: the methods that a library or the language calls with no call of them written; 318 to 322 are other branches'
	324: "a1df2b460fc46b0a656e5a6b6556a13f1c2d720e8a31061af48eb188b28bd833", // 314 with what a Ruby query asks of other tables: its joins, conditions on their columns, the condition of an association, and a query kept in a local; the numbers between are other branches'
	325: "ee83fc5ea5f3b66e91e64a1acd6483244e48d6196a19a540385053304692c7fd", // 318 with the meaning of a fact changed: a method of Go that a library may call on a value it is handed has an open caller set in the reach record, and a call of a value of a type parameter that stands for functions is a call of that value; the numbers between are other branches'
	326: "d59c5d9d7eec9a3bae2ab5d4c34f87d5b6164d51aa742fe12ddf07c932cf33c2", // 318 with what a schema's own checks say of a table (314: exactly one of these columns is filled, this one always, these values only) and with what of a schema isn't read; 319 to 325 are other branches'
	327: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 326 with how a type comes to stand for another (Profile.Subtypes, 321 on its branch)
	328: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 327, its shape unchanged, with 320: a member that an object literal writes under its stated type's name is found in it by a read that knows no type
	330: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 328 with what a Ruby query asks of other tables (324 on its branch); 329 is another branch's
	332: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 330, its shape unchanged, with the routes of JAX-RS: an index made before has none
	333: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 330 with the columns that a new Ruby record is made with as written by the save that follows, and the class of a local whose assignments all give a record of one; 331 and 332 are other branches'
	334: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 328, its shape unchanged, with the meaning of a fact changed: the callers of a method are open where an object of its class, or the class, is given to code outside (ReachRecord.Escapes, ValueFlowRecord.EscapeFn); before, they were said to be all known; 329 to 333 are other branches'
	341: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 333 with the meaning of 325: a method of Go that a library may call on a value it is handed has an open caller set in the reach record, and a call of a value of a type parameter that stands for functions is a call of that value; 334 to 340 are other branches'
	343: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 341 with the meaning of 334: the callers of a method are open where an object of its class, or the class, is given to code outside; 342 is another branch's
	344: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 343, its shape unchanged, with the routes of JAX-RS: what stands in front of them, the handlers of sub-resources, and libraries whose version no file states (332 on its branch)
	345: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 344, its shape unchanged, with classes of Ruby made by Class.new(value): which class such a value is, and which calls stay open for it (322, 334, 338 and 347 on its branch)
	347: "3a3fd3bf8758255271e6263c455ab61f4546b09fe5e4fef54e39f40c80c35b9f", // 343, its shape unchanged, with what Ruby states: a class made while the program runs opens the calls of the methods it defines, no longer every call; 344 to 346 are other branches'
	349: "95c0819dfb45d9c778d1fb8e4cfe64e052f1c9b8f74ec126ba82a589e5ca734e", // 344 with the calls of a client that is written from a schema file as the statements they send (Prisma), an access known by the names in the call alone (AccessByName), and the type of an exported const from its initialiser; the numbers between are other branches'
	352: "95c0819dfb45d9c778d1fb8e4cfe64e052f1c9b8f74ec126ba82a589e5ca734e", // 345 with the calls of Prisma's client on the tables of its schema file (349 on its branch): their kind, their columns, and whether the table is known by its name only; the numbers between are other branches'
	354: "95c0819dfb45d9c778d1fb8e4cfe64e052f1c9b8f74ec126ba82a589e5ca734e", // 352, its shape unchanged, with more rows of one kind: what a file imports and exports again has an AttributeExport row on its import; 353 is another branch's
	357: "0424fb5511386a8fc69549902132660e61d36645a7cec5ede6b47ae5fb6327f3", // 352 with what TypeScript hands out: a file's exports that nobody imports are known for that (UnimportedExport), and a function that a library or the language itself calls says so (LibraryCalls, LanguageCalls); the numbers between are other branches'
	359: "95c0819dfb45d9c778d1fb8e4cfe64e052f1c9b8f74ec126ba82a589e5ca734e", // 352, its shape unchanged, with the meaning of a fact wider: a function that a module with "use server" exports, or that has it in its body, is DeclOutside, as a request calls it; before, the program's own calls of it were said to be all; the numbers between are other branches'
	361: "0424fb5511386a8fc69549902132660e61d36645a7cec5ede6b47ae5fb6327f3", // 357, its shape unchanged, with more rows of one kind (354 on its branch): what a file imports and exports again has an AttributeExport row on its import; 358 to 360 are other branches'
	362: "0424fb5511386a8fc69549902132660e61d36645a7cec5ede6b47ae5fb6327f3", // 361, its shape unchanged, with the meaning of a fact wider (359 on its branch): a function that a module with "use server" exports, or that has it in its body, is DeclOutside, as a request calls it; before, the program's own calls of it were said to be all
	363: "0424fb5511386a8fc69549902132660e61d36645a7cec5ede6b47ae5fb6327f3", // 362, its shape unchanged, with the meaning of a fact changed for C: a compiler's checked form of a C library function (a strcpy that Apple's or glibc's headers make __builtin___strcpy_chk) is stored as the plain call, so the copies and the text builders leave their origin; a read of a standard stream is stored under the standard's name (c.stderr, not Apple's __stderrp); libkern's inline byte swaps, which htons ends in on macOS, are known to only compute
}

func TestModelVersionMatchesShape(t *testing.T) {
	require.Equal(t, shapeOfVersion[ModelVersion], ShapeHash,
		"the model's shape changed: increment ModelVersion and record its ShapeHash in shapeOfVersion")
}

// versionRow is a row of shapeOfVersion as this file writes it: the version and what it says of itself, which begins
// with the version it builds on.
var versionRow = regexp.MustCompile(`(?m)^\t(\d+): +"[0-9a-f]{64}", // ((\d*).*)$`)

// TestExposureVersionIsInTheNumbering: ExposureVersion is a version whose row names it, and every later version builds
// on it. A branch renumbered in a merge moves its row, and one that builds on an older version has not its facts; both
// fail here until ExposureVersion is the number that has them.
func TestExposureVersionIsInTheNumbering(t *testing.T) {
	_, self, _, ok := runtime.Caller(0)
	require.True(t, ok)
	src, err := os.ReadFile(filepath.Base(self)) // this file, in the folder the tests run in
	require.NoError(t, err)
	says, base := map[int]string{}, map[int]int{}
	for _, m := range versionRow.FindAllStringSubmatch(string(src), -1) {
		v, err := strconv.Atoi(m[1])
		require.NoError(t, err)
		says[v] = m[2]
		if b, err := strconv.Atoi(m[3]); err == nil {
			base[v] = b
		}
	}
	const first = int(ExposureVersion)
	require.Contains(t, says[first], "ExposureVersion")
	for v := range shapeOfVersion {
		at := int(v)
		for at > first {
			b, ok := base[at]
			require.True(t, ok && b < at, "the row of version %d does not begin with the version it builds on", at)
			at = b
		}
		require.True(t, int(v) < first || at == first, "version %d does not build on %d, whose exposure states may be believed", v, first)
	}
}

// TestEnvironmentNamesVersion: EnvironmentNamesVersion is a version of the numbering, and what is written today has it.
func TestEnvironmentNamesVersion(t *testing.T) {
	require.Contains(t, shapeOfVersion, uint32(EnvironmentNamesVersion))
	require.GreaterOrEqual(t, ModelVersion, uint32(EnvironmentNamesVersion))
}
