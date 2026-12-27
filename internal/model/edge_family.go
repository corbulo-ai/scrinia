package model

import "slices"

// Family returns the family of k; FamilyInvalid for EdgeInvalid and values outside the enum.
func (k EdgeKind) Family() EdgeFamily {
	switch {
	case k >= EdgeVOperand && k <= EdgeVCatalogueHop:
		return FamilyValue
	case k >= EdgeCNext && k <= EdgeCExit:
		return FamilyControl
	case k >= EdgeKStatic && k <= EdgeKFallback:
		return FamilyCall
	case k >= EdgeWKeyDispatch && k <= EdgeWConfigBind:
		return FamilyWiring
	case k >= EdgeTEmbeds && k <= EdgeTConstructs:
		return FamilyType
	case k >= EdgeDContains && k <= EdgeDRequires:
		return FamilyContain
	}
	return FamilyInvalid
}

// Implicit reports whether edges of kind k are stored as a column of another table rather than as edge rows.
func (k EdgeKind) Implicit() bool {
	return slices.Contains(implicitEdgeKinds, k)
}

var implicitEdgeKinds = []EdgeKind{
	EdgeVOperand, EdgeVPointsTo, EdgeVFieldSameObject, EdgeVCatalogueHop, EdgeDContains, EdgeDGeneratedFrom, EdgeDRequires,
	EdgeWWireMap, EdgeWConfigBind,
	// the successor kinds of a Branch and a Select exit are the Succs.Kind column, never rows
	EdgeCTrue, EdgeCFalse, EdgeCSelectArm, EdgeCDefault,
}
