package translate

import "github.com/corbulo-ai/scrinia/internal/model"

// AbsentBody is the body stored for a callable spanning file offsets [start, end) whose translation passed the
// MaxOpsPerCallable fuse (lang.Fuse): one not-modelled record over the whole body (row, OpaqueTruncated,
// reason Budget, every layer open, from syntax) and an exit that never returns, with exit's provenance; no other op,
// so no reader takes a partial body for a whole one.
func AbsentBody(lang model.LanguageID, row Row, start, end int, exit model.Provenance) (*model.Body, error) {
	b := NewBody(lang, start)
	site := b.Site(start, end)
	b.Start(b.Block())
	b.OpaqueStmt(OpaqueSpec{Row: row, Kind: model.OpaqueTruncated, Reason: model.ReasonBudget,
		Open: model.LayerControl | model.LayerValue | model.LayerCall, Site: site, Sym: model.NoSym},
		model.Prov(model.BasisSyntax, model.CompletenessOpen))
	if b.Live() {
		b.Ops().NoReturn(site, exit)
	}
	return b.Finish()
}
