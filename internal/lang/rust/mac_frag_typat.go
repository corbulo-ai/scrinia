package rust

// Type and pattern extents (fragExtent's ty and pat): the Reference's "Types" and "Patterns", read at one level of
// token trees.

// ty reads a type at i; plus allows `+` bounds after a path (a bare trait object), as the ty fragment does.
func (s fragScan) ty(i int, plus bool) int {
	if i >= len(s.ts) {
		return 0
	}
	t := s.ts[i]
	if t.kind == tkGroup {
		if t.text == "{" {
			return 0
		}
		return i + 1
	}
	switch t.text {
	case "!", "_":
		return i + 1
	case "&", "&&":
		i++
		if i < len(s.ts) && s.ts[i].kind == tkLifetime {
			i++
		}
		if s.kw(i, "mut") {
			i++
		}
		return s.ty(i, false)
	case "*":
		if !s.kw(i+1, "const") && !s.kw(i+1, "mut") {
			return 0
		}
		return s.ty(i+2, false)
	case "impl", "dyn":
		if t.kind == tkIdent {
			return s.bounds(i+1, plus)
		}
	case "for":
		if t.kind == tkIdent {
			if s.at(i+1) != "<" {
				return 0
			}
			j := s.angle(i + 1)
			if j == 0 {
				return 0
			}
			if s.fnStart(j) {
				return s.fnPointer(j)
			}
			return s.bounds(j, plus)
		}
	}
	if s.fnStart(i) {
		return s.fnPointer(i)
	}
	if !s.pathStart(i) {
		return 0
	}
	if i = s.path(i, true); i == 0 {
		return 0
	}
	if s.at(i) == "!" && i+1 < len(s.ts) && s.ts[i+1].kind == tkGroup {
		return i + 2
	}
	if plus && s.at(i) == "+" {
		return s.bounds(i+1, true)
	}
	return i
}

// fnStart reports whether a function pointer type starts at i: [unsafe] [extern ["abi"]] fn.
func (s fragScan) fnStart(i int) bool {
	if s.kw(i, "unsafe") {
		i++
	}
	if s.kw(i, "extern") {
		i++
		if i < len(s.ts) && s.ts[i].kind == tkLiteral {
			i++
		}
	}
	return s.kw(i, "fn")
}

// fnPointer reads `[unsafe] [extern "abi"] fn(…) [-> T]` at i.
func (s fragScan) fnPointer(i int) int {
	for !s.kw(i, "fn") {
		i++
	}
	if !s.group(i+1, "(") {
		return 0
	}
	i += 2
	if s.at(i) == "->" {
		return s.ty(i+1, false)
	}
	return i
}

// bounds reads type parameter bounds at i: `Trait + 'a + ?Sized + for<'b> Fn(&'b u8)` (one bound when !plus).
func (s fragScan) bounds(i int, plus bool) int {
	for {
		if i = s.bound(i); i == 0 {
			return 0
		}
		if !plus || s.at(i) != "+" {
			return i
		}
		i++
	}
}

func (s fragScan) bound(i int) int {
	if i < len(s.ts) && s.ts[i].kind == tkLifetime {
		return i + 1
	}
	if s.group(i, "(") {
		return i + 1
	}
	if s.kw(i, "use") {
		if s.at(i+1) != "<" {
			return 0
		}
		return s.angle(i + 1)
	}
	switch {
	case s.at(i) == "?":
		i++
	case s.at(i) == "~" && s.kw(i+1, "const"):
		i += 2
	case s.kw(i, "const") || s.kw(i, "async"):
		i++
	case s.group(i, "[") && len(s.ts[i].kids) == 1 && s.ts[i].kids[0].text == "const":
		i++
	}
	if s.kw(i, "for") {
		if s.at(i+1) != "<" {
			return 0
		}
		if i = s.angle(i + 1); i == 0 {
			return 0
		}
	}
	if !s.pathStart(i) {
		return 0
	}
	return s.path(i, true)
}

// pat reads a pattern at i; top allows alternatives (`a | b`, a leading `|`), as the pat fragment does and pat_param
// does not.
func (s fragScan) pat(i int, top bool) int {
	if top && s.at(i) == "|" {
		i++
	}
	for {
		if i = s.patOne(i); i == 0 {
			return 0
		}
		if !top || s.at(i) != "|" {
			return i
		}
		i++
	}
}

// patOne reads one pattern without alternatives at i.
func (s fragScan) patOne(i int) int {
	if i >= len(s.ts) {
		return 0
	}
	t := s.ts[i]
	switch t.kind {
	case tkGroup:
		if t.text == "{" {
			return 0
		}
		return i + 1
	case tkLiteral:
		return s.patRange(i + 1)
	case tkLifetime:
		return 0
	case tkIdent, tkPunct:
	}
	switch t.text {
	case "_":
		return i + 1
	case "-":
		if i+1 < len(s.ts) && s.ts[i+1].kind == tkLiteral {
			return s.patRange(i + 2)
		}
		return 0
	case "&", "&&":
		i++
		if s.kw(i, "mut") {
			i++
		}
		return s.patOne(i)
	case "..":
		if s.rangeEndStart(i + 1) {
			return s.rangeEnd(i + 1)
		}
		return i + 1
	case "..=", "...":
		return s.rangeEnd(i + 1)
	}
	if t.kind == tkIdent {
		switch t.text {
		case "true", "false":
			return i + 1
		case "box":
			return s.patOne(i + 1)
		case "const":
			if !s.group(i+1, "{") {
				return 0
			}
			return s.patRange(i + 2)
		case "ref", "mut":
			if t.text == "ref" && s.kw(i+1, "mut") {
				i++
			}
			i++
			if !s.ident(i) {
				return 0
			}
			i++
			if s.at(i) == "@" {
				return s.patOne(i + 1)
			}
			return i
		}
	}
	if !s.pathStart(i) {
		return 0
	}
	single := s.ident(i) && s.at(i+1) != "::"
	if i = s.path(i, false); i == 0 {
		return 0
	}
	switch {
	case s.at(i) == "!" && i+1 < len(s.ts) && s.ts[i+1].kind == tkGroup:
		return i + 2
	case s.group(i, "(") || s.group(i, "{"):
		return i + 1
	case single && s.at(i) == "@":
		return s.patOne(i + 1)
	}
	return s.patRange(i)
}

// patRange reads what may follow a range pattern's lower bound at i: `..=`, `...` or `..` and the upper bound.
func (s fragScan) patRange(i int) int {
	switch s.at(i) {
	case "..=", "...":
		return s.rangeEnd(i + 1)
	case "..":
		if s.rangeEndStart(i + 1) {
			return s.rangeEnd(i + 1)
		}
		return i + 1
	}
	return i
}

func (s fragScan) rangeEndStart(i int) bool {
	if i >= len(s.ts) {
		return false
	}
	if s.ts[i].kind == tkLiteral || s.at(i) == "-" {
		return true
	}
	return s.pathStart(i)
}

// rangeEnd reads a range pattern's upper bound: a literal, a negated literal, a path or a const block.
func (s fragScan) rangeEnd(i int) int {
	switch {
	case i < len(s.ts) && s.ts[i].kind == tkLiteral:
		return i + 1
	case s.at(i) == "-" && i+1 < len(s.ts) && s.ts[i+1].kind == tkLiteral:
		return i + 2
	case s.kw(i, "const") && s.group(i+1, "{"):
		return i + 2
	case s.pathStart(i):
		return s.path(i, false)
	}
	return 0
}
