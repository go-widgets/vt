package vt

// Mode is a set of the private modes the caller needs to know about: they
// change what the application on the other side of the pty expects to read
// (xterm ctlseqs, "DEC Private Mode Set (DECSET)").
type Mode uint16

// The recorded modes. The mouse modes are exclusive: the last one set wins,
// resetting any of them clears all three (xterm's behaviour).
const (
	ModeAppCursor      Mode = 1 << iota // DECCKM, ?1: cursor keys send SS3
	ModeKeypad                          // DECNKM ?66 or ESC = / ESC >: application keypad
	ModeMouseX10                        // ?1000: report presses and releases
	ModeMouseDrag                       // ?1002: also drags
	ModeMouseAny                        // ?1003: all motion
	ModeMouseSGR                        // ?1006: SGR mouse encoding
	ModeFocus                           // ?1004: focus in/out reports
	ModeBracketedPaste                  // ?2004
	ModeSync                            // ?2026: synchronized output (the renderer holds frames)
)

func modeBit(n int) Mode {
	switch n {
	case 1:
		return ModeAppCursor
	case 66:
		return ModeKeypad
	case 1000:
		return ModeMouseX10
	case 1002:
		return ModeMouseDrag
	case 1003:
		return ModeMouseAny
	case 1004:
		return ModeFocus
	case 1006:
		return ModeMouseSGR
	case 2004:
		return ModeBracketedPaste
	case 2026:
		return ModeSync
	}
	return 0
}

// Modes is the set of recorded modes now on.
func (t *Term) Modes() Mode { return t.modes }

// Has reports whether every mode in m is on.
func (t *Term) Has(m Mode) bool { return t.modes&m == m }

// SetReply sets the function that receives the answers to the queries the
// stream makes (DA1, DSR, DECRQM, the kitty flags query), to be written to the
// pty. f is called synchronously from inside Write, on the writer's
// goroutine, with a slice it must not keep: it must not block (a blocked reply
// stalls the terminal, and a program that waits for the answer before reading
// more would deadlock) and must not call back into the Term. Queue the bytes
// and return, or write to a pty with a deadline. Each query answers with at
// most a few dozen bytes, but a stream may hold many queries: bounding the
// total is for f. nil, the default, drops the answers.
func (t *Term) SetReply(f func([]byte)) { t.reply = f }

func (t *Term) answer(s string) {
	if t.reply != nil {
		t.reply([]byte(s))
	}
}

// itoa is strconv.Itoa for the small non-negative numbers of a report.
func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}

// query handles the two sequences that carry an intermediate or private
// marker and are answered rather than applied: DECRQM (CSI [?] Ps $ p) and the
// kitty keyboard flags query (CSI ? u, no flag is supported). It reports
// whether the sequence was one of them.
func (t *Term) query(final byte) bool {
	switch {
	case t.inter == '$' && final == 'p' && (t.priv == 0 || t.priv == '?'):
		t.reportMode(t.raw(0), t.priv == '?')
		return true
	case t.inter == 0 && t.priv == '?' && final == 'u':
		t.answer("\x1b[?0u")
		return true
	}
	return false
}

// reportMode answers DECRQM: CSI [?] Ps ; Pm $ y with Pm 1 set, 2 reset,
// 0 not recognised (xterm ctlseqs, "Request ANSI Mode").
func (t *Term) reportMode(n int, private bool) {
	pm := 0
	on := func(v bool) int {
		if v {
			return 1
		}
		return 2
	}
	if private {
		switch n {
		case 6:
			pm = on(t.origin)
		case 7:
			pm = on(t.autowrap)
		case 25:
			pm = on(t.cursorOn)
		case 47, 1047, 1049:
			pm = on(t.useAlt)
		case 1, 66, 1000, 1002, 1003, 1004, 1006, 2004, 2026:
			pm = on(t.Has(modeBit(n)))
		}
	} else if n == 4 {
		pm = on(t.insert)
	} else if n == 20 {
		pm = on(t.lnm)
	}
	p := ""
	if private {
		p = "?"
	}
	t.answer("\x1b[" + p + itoa(n) + ";" + itoa(pm) + "$y")
}
