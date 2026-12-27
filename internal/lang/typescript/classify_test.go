package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// TestClassifyMarkupDocument (T1): a Qt Linguist translation file (bitcoin's src/qt/locale/*.ts: an XML declaration,
// then <!DOCTYPE TS> and a <TS> root) shares TypeScript's extension and is no program: it is ignored as none of the
// language's content. TypeScript source opening with a type assertion or a comment stays source.
func TestClassifyMarkupDocument(t *testing.T) {
	var l Language
	for p, src := range map[string]string{
		"src/qt/locale/bitcoin_de.ts": "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<!DOCTYPE TS>\n<TS version=\"2.1\" language=\"de\">\n<context>\n</context>\n</TS>\n",
		"src/qt/locale/bitcoin_fr.ts": "\xef\xbb\xbf<!DOCTYPE TS>\n<TS version=\"2.1\" language=\"fr\">\n</TS>\n",
	} {
		c, err := l.Classify(p, []byte(src), nil)
		require.NoError(t, err)
		require.Equal(t, lang.IgnoredNotLanguage, c.Ignored, p)
	}
	for p, src := range map[string]string{
		"src/a.ts":  "<TS>value;\nexport const x = 1;\n",
		"src/b.ts":  "// <?xml in a comment\nexport const y = 2;\n",
		"src/c.tsx": "export const el = <div>hi</div>;\n",
	} {
		c, err := l.Classify(p, []byte(src), nil)
		require.NoError(t, err)
		require.Equal(t, lang.NotIgnored, c.Ignored, p)
	}
}
