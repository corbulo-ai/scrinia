package pipeline

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/datadoc"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// giveRecords hands steps that read a data format's records in their own files (lang.RecordReader) the format's reader
// with the catalogue's rules of it. Their digest covers the format's version, the rules' and the code applying them.
func giveRecords(st lang.Steps, formats []lang.Format, cat *catalog.Catalog) error {
	rr, ok := st.(lang.RecordReader)
	if !ok {
		return nil
	}
	for _, f := range formats {
		if f.Name() != rr.RecordFormat() {
			continue
		}
		rules, digest := cat.Docs(f.Name())
		v := f.Version()
		dv, err := datadoc.Code()
		if err != nil {
			return err
		}
		rr.ReadRecords(lang.Records{
			Digest: run.KeyOf([]byte("records of a language's files"), v[:], dv[:], digest[:]),
			Add: func(b *model.FileBuilder, file lang.File, content []byte, beside func(string) (string, bool)) error {
				df, err := f.Read(file, content)
				if err != nil {
					return err
				}
				size, err := lang.Offset32(len(content))
				if err != nil {
					return err
				}
				return datadoc.AddRecord(b, file, size, df, rules, beside)
			},
		})
		return nil
	}
	return fmt.Errorf("a language reads records of format %s, which is not registered", rr.RecordFormat())
}
