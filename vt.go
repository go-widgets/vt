// Package vt is a small terminal emulator: it takes the bytes a program wrote
// to a terminal and keeps the screen they leave, as cells with a character, a
// colour and attributes. It reads no input and, unless SetReply is called,
// writes nothing back. With a reply function it answers only the fixed queries
// DA1, DSR 5n and 6n, DECRQM and the kitty keyboard flags query (modes.go);
// there is no answerback text, title or clipboard, so a hostile stream can
// change the screen and provoke those fixed answers, nothing else. The private
// modes 1 66 1000 1002 1003 1004 1006 2004 and 2026 are recorded for the
// caller (Modes), not acted on.
//
// The parser is the state machine of ECMA-48 clause 5.4 (CSI P..P I..I F:
// parameter bytes 03/00-03/15, intermediate bytes 02/00-02/15, a final byte
// 04/00-07/14), as xterm's control sequences document it, in the subset a
// screen needs: the C0 controls BS HT LF VT FF CR SO SI; ESC 7 8 c D E M H and
// the designation of the DEC special graphics set; CSI @ A B C D E F G H I J K
// L M P S T X Z ^ ` a b d e f g h l m r s u, with the private modes 6 7 25 47
// 1047 1049 and the ANSI modes 4 (insert) and 20 (new line); SGR with 16, 256 and direct colours (the
// semicolon and the colon forms). OSC, DCS, APC, PM and SOS strings are read
// to their terminator and dropped. The 8-bit C1 controls are not recognised
// (a code point U+0080..U+009F is dropped), so that UTF-8 text cannot start a
// sequence. Combining marks are dropped: a cell holds one code point.
//
// Every operation is bounded by the screen's size; Work counts the cells the
// stream made it touch, so that a caller can refuse a stream that makes the
// emulator do far more than it was given bytes.
//
// A host that copies and redraws uses three more things (text.go): Text, the
// text between two positions of the whole history, with autowrapped lines
// joined as Ghostty does; Version, which changes whenever the model does, so
// that a frame can be skipped; and SetNewlineMode, LF returning the carriage.
package vt

import (
	"bytes"
	"unicode"
	"unicode/utf8"
)

// Attr is a set of text attributes.
type Attr uint8

// The attributes.
const (
	Bold Attr = 1 << iota
	Faint
	Italic
	Underline
	Blink
	Inverse
	Hidden
	Strike
)

// Color is a cell's colour: 0 the default, an index into the 256 colours, or a
// direct colour.
type Color uint32

// Kinds of colour.
const (
	kindIndexed = 1 << 24
	kindRGB     = 2 << 24
)

// Indexed is the colour n of the 256.
func Indexed(n int) Color { return Color(kindIndexed | n&255) }

// RGB is a direct colour.
func RGB(r, g, b uint8) Color { return Color(kindRGB | uint32(r)<<16 | uint32(g)<<8 | uint32(b)) }

// IsDefault reports whether c is the default colour.
func (c Color) IsDefault() bool { return c == 0 }

// Index returns the index and true for an indexed colour.
func (c Color) Index() (int, bool) {
	if c&0xff000000 == kindIndexed {
		return int(c & 255), true
	}
	return 0, false
}

// Direct returns the components and true for a direct colour.
func (c Color) Direct() (r, g, b uint8, ok bool) {
	if c&0xff000000 == kindRGB {
		return uint8(c >> 16), uint8(c >> 8), uint8(c), true
	}
	return 0, 0, 0, false
}

// Cell is one position of the screen. A wide character takes two cells: the
// first (Wide 1) holds it, the second (Wide 2) is its tail and holds nothing.
type Cell struct {
	R      rune
	FG, BG Color
	A      Attr
	Wide   uint8
}

// Limits of the emulator's screen.
const (
	MaxCols = 1000
	MaxRows = 500
)

type state uint8

const (
	stGround state = iota
	stEsc
	stEscInter
	stCSI // parameter bytes
	stCSIInter
	stCSIIgnore
	stOSC    // ended by BEL or ST
	stString // DCS, SOS, PM, APC: ended by ST
	stStrEsc // ESC inside a string
)

const maxParams = 32

type pen struct {
	fg, bg Color
	a      Attr
}

type savedCursor struct {
	x, y     int
	wrap     bool
	p        pen
	charsets [2]byte
	gl       int
	origin   bool
}

// Term is a terminal screen.
type Term struct {
	cols, rows int
	main, alt  [][]Cell
	g          [][]Cell
	// wrapMain[y] and wrapAlt[y]: row y continues on row y+1 (it was left by
	// autowrap), which a resize uses to reflow the line.
	wrapMain, wrapAlt []bool
	sb                scrollback
	viewOff           int
	useAlt            bool
	x, y              int
	wrap              bool
	p                 pen
	savedMain         savedCursor
	savedAlt          savedCursor
	top, bot          int
	tabs              []bool

	autowrap, origin, insert, cursorOn bool
	charsets                           [2]byte // 'B' ASCII, '0' DEC special graphics
	gl                                 int
	last                               rune

	st      state
	priv    byte
	inter   byte
	params  [maxParams]int
	seps    [maxParams]byte
	nparams int
	haveNum bool

	utf     rune
	utfNeed int
	utfLo   byte // the range the next continuation byte must fall in
	utfHi   byte

	dirty []span // per row, the columns changed since the damage was cleared
	full  bool   // the whole screen must be redrawn
	work  uint64
	// asciiTaken counts the bytes asciiRun took: the only observable difference
	// between the run path and the byte-by-byte one, which settle the same
	// cells, so a test can tell that feedAll sent printable ASCII to it.
	asciiTaken uint64
	// csiTaken counts the sequences csiRun ran, for the same reason.
	csiTaken uint64

	modes Mode
	reply func([]byte)

	sel     selState
	selKeep bool // a scroll that keeps every line: its row copies change no text

	// scratch of scrollUp and scrollDown, kept to move rows without allocating:
	// the row slices set aside while the others shift, and which of the rows a
	// scroll down blanks held blanks already
	rowTmp  [][]Cell
	sameTmp []bool

	// the run of characters printRun has printed and flushRun has not yet settled
	runN                               int // characters in it; 0 = none
	runY, runLo, runHi, runDlo, runDhi int
	perCell                            bool // test hook: settle every character on its own

	ver   uint64 // Version
	epoch uint64 // Epoch
	lnm   bool   // new line mode: LF also returns the carriage
}

// span is the columns [lo, hi) of a row that changed; lo == hi is a clean row.
// uint16 holds MaxCols.
type span struct{ lo, hi uint16 }

// Damage is how much of the screen changed since the damage was last cleared,
// with the same three states as Ghostty's render state.
type Damage uint8

const (
	// DamageNone: nothing to redraw.
	DamageNone Damage = iota
	// DamagePartial: redraw the rows DirtyRows lists, each within DirtySpan.
	DamagePartial
	// DamageFull: redraw everything (a scroll of the whole screen, resize,
	// reset, screen switch). A scroll inside margins is Partial.
	DamageFull
)

// New is a blank screen of cols by rows, or nil when either is outside
// 1..MaxCols and 1..MaxRows.
func New(cols, rows int) *Term {
	if cols < 1 || cols > MaxCols || rows < 1 || rows > MaxRows {
		return nil
	}
	t := &Term{cursorOn: true}
	t.sb.limit = DefaultScrollback
	t.alloc(cols, rows)
	t.reset()
	return t
}

func (t *Term) alloc(cols, rows int) {
	t.cols, t.rows = cols, rows
	t.main = t.grid(cols, rows)
	t.alt = t.grid(cols, rows)
	t.wrapMain, t.wrapAlt = make([]bool, rows), make([]bool, rows)
	t.g = t.main
	t.useAlt = false
	t.dirty = make([]span, rows)
	t.tabs = make([]bool, cols)
}

func (t *Term) grid(cols, rows int) [][]Cell {
	g := make([][]Cell, rows)
	cells := make([]Cell, cols*rows)
	for i := range cells {
		cells[i].R = ' '
	}
	for i := range g {
		g[i] = cells[i*cols : (i+1)*cols : (i+1)*cols]
	}
	return g
}

func (t *Term) reset() {
	t.epoch++
	for _, g := range [][][]Cell{t.main, t.alt} {
		for _, row := range g {
			for i := range row {
				row[i] = Cell{R: ' '}
			}
		}
	}
	clear(t.wrapMain)
	clear(t.wrapAlt)
	t.ClearSelection()
	t.sb.clear()
	t.viewOff = 0
	t.g, t.useAlt = t.main, false
	t.x, t.y, t.wrap = 0, 0, false
	t.p = pen{}
	t.top, t.bot = 0, t.rows-1
	t.autowrap, t.origin, t.insert, t.cursorOn = true, false, false, true
	t.charsets, t.gl = [2]byte{'B', 'B'}, 0
	t.savedMain, t.savedAlt = savedCursor{charsets: [2]byte{'B', 'B'}}, savedCursor{charsets: [2]byte{'B', 'B'}}
	for i := range t.tabs {
		t.tabs[i] = i%8 == 0
	}
	t.st, t.utfNeed = stGround, 0
	t.modes, t.lnm = 0, false
	t.markAll()
}

// Cols and Rows are the screen's size.
func (t *Term) Cols() int { return t.cols }

// Rows is the screen's height.
func (t *Term) Rows() int { return t.rows }

// Cursor is the cursor's position (0-based) and whether it is shown.
func (t *Term) Cursor() (x, y int, visible bool) { return t.x, t.y, t.cursorOn }

// Work is the number of cells the stream has made the emulator touch, a row's
// damage record counting as one.
func (t *Term) Work() uint64 { return t.work }

// Cell returns the cell at row y, column x; the blank cell outside the screen.
func (t *Term) Cell(y, x int) Cell {
	if y < 0 || y >= t.rows || x < 0 || x >= t.cols {
		return Cell{R: ' '}
	}
	return t.g[y][x]
}

// Damage says how much of the screen changed since the damage was last
// cleared. The cursor is not damage: a host draws it from Cursor, as Ghostty's
// renderer does. Rewriting a cell with the value it already holds is not damage
// either (Version still moves, and the selection is still cleared). What a
// scrolled-back view shows is damaged when it changes, whatever the live screen
// did.
func (t *Term) Damage() Damage {
	if t.full {
		return DamageFull
	}
	for _, s := range t.dirty {
		if s.hi > s.lo {
			return DamagePartial
		}
	}
	return DamageNone
}

// DirtyRows appends the rows changed since the damage was last cleared, in
// order, to dst[:0] and returns it; it allocates nothing when dst has the
// capacity. It clears nothing. Under DamageFull a host redraws every row,
// whatever this lists.
func (t *Term) DirtyRows(dst []int) []int {
	dst = dst[:0]
	for y, s := range t.dirty {
		if s.hi > s.lo {
			dst = append(dst, y)
		}
	}
	return dst
}

// DirtySpan is the columns [x0, x1) of row y changed since the damage was last
// cleared; x0 == x1 when the row is clean or outside the screen. Outside the
// span the row is as it was, so a host may redraw only that part of it. A cell
// rewritten with the value it holds is not in the span.
func (t *Term) DirtySpan(y int) (x0, x1 int) {
	if y < 0 || y >= t.rows {
		return 0, 0
	}
	s := t.dirty[y]
	return int(s.lo), int(s.hi)
}

// ClearDamage forgets the damage: a host calls it once it has redrawn.
func (t *Term) ClearDamage() {
	clear(t.dirty)
	t.full = false
}

// TakeDirty returns the rows changed since the last call, in order, and
// clears the damage. It allocates; DirtyRows and ClearDamage do not.
func (t *Term) TakeDirty() []int {
	out := t.DirtyRows(nil)
	t.ClearDamage()
	return out
}

// mark records that columns [x0, x1) of row y changed; x0 < x1. While the view
// is scrolled back into history, a live row is shown elsewhere on the screen, or
// not at all, so any change is Full damage (vt#8 did the same in TakeDirty).
// Under Full every span already covers its whole row: nothing to record.
func (t *Term) mark(y, x0, x1 int) {
	t.selTouch(y, x0, x1)
	t.ver++
	if t.full {
		return
	}
	if t.ViewOffset() > 0 {
		t.markAll()
		return
	}
	s := &t.dirty[y]
	if s.hi == s.lo {
		s.lo, s.hi = uint16(x0), uint16(x1)
		return
	}
	s.lo, s.hi = min(s.lo, uint16(x0)), max(s.hi, uint16(x1))
}

// markRows is mark(y, 0, cols) for each row y0 <= y < y1, in one pass: the
// view and Full checks are made once, not per row. Same damage, same Version.
func (t *Term) markRows(y0, y1 int) {
	if y0 >= y1 { // no row of the screen shifted; a scroll that moves a scrolled-back view reports it in pushScrollback
		return
	}
	for y := y0; y < y1 && t.sel.on; y++ {
		t.selTouch(y, 0, t.cols)
	}
	t.ver += uint64(y1 - y0)
	if t.full {
		return
	}
	if t.ViewOffset() > 0 {
		t.markAll()
		return
	}
	for y := y0; y < y1; y++ {
		t.dirty[y] = span{0, uint16(t.cols)}
	}
}

// rewrote records that columns [x0, x1) of row y were written with the value
// they held: nothing is damaged, but it is still a write to the selection
// (which a cell written inside it clears, changed or not) and to Version.
func (t *Term) rewrote(y, x0, x1 int) {
	t.selTouch(y, x0, x1)
	t.ver++
}

// markAll damages the whole screen. It touches a span per row, unless the damage
// is Full already: every span then covers its whole row. Work counts the spans
// in both cases, so that damaging a screen already Full still costs Work.
func (t *Term) markAll() {
	t.ver++
	t.work += uint64(len(t.dirty))
	if t.full {
		return
	}
	t.full = true
	for i := range t.dirty {
		t.dirty[i] = span{0, uint16(t.cols)}
	}
}

// Resize changes the screen's size. The main screen and its scrollback are
// reflowed to the new width (lines that autowrap joined are re-wrapped, the
// cursor stays on its character, and rows that no longer fit go to
// scrollback); the alternate screen keeps what fits at the top left. The
// margins are reset and the cursor kept on the screen. A size outside the
// limits is refused (false) and changes nothing.
func (t *Term) Resize(cols, rows int) bool {
	if cols < 1 || cols > MaxCols || rows < 1 || rows > MaxRows {
		return false
	}
	if cols == t.cols && rows == t.rows {
		return true
	}
	move := func(old [][]Cell) [][]Cell {
		g := t.grid(cols, rows)
		for y := 0; y < rows && y < len(old); y++ {
			copy(g[y], old[y])
			if c := &g[y][cols-1]; c.Wide == 1 { // its tail was cut off
				*c = Cell{R: ' ', BG: c.BG}
			}
			// no row continues after a crop, so a spacer head is a plain blank
			for x := range g[y] {
				if g[y][x].Wide == spacerHead {
					g[y][x].Wide = 0
				}
			}
		}
		return g
	}
	// the main screen and its history are reflowed, the alternate screen cropped
	t.ClearSelection() // its lines are renumbered
	t.reflowMain(cols, rows)
	t.alt, t.wrapAlt = move(t.alt), make([]bool, rows)
	if t.useAlt {
		t.g = t.alt
	} else {
		t.g = t.main
	}
	oldTabs := t.tabs
	t.cols, t.rows = cols, rows
	t.tabs = make([]bool, cols)
	for i := range t.tabs {
		if i < len(oldTabs) {
			t.tabs[i] = oldTabs[i]
		} else {
			t.tabs[i] = i%8 == 0
		}
	}
	t.dirty, t.full = make([]span, rows), false // the new spans are empty: markAll below must fill them
	t.top, t.bot = 0, rows-1
	t.x, t.y = min(t.x, cols-1), min(t.y, rows-1)
	if t.useAlt {
		t.wrap = false
	}
	t.markAll()
	return true
}

// Write feeds the terminal bytes the program wrote. A sequence or a UTF-8
// character may be split between two calls.
func (t *Term) Write(p []byte) {
	before := t.look()
	t.feedAll(p)
	if t.look() != before {
		t.ver++
	}
}

func (t *Term) feedAll(p []byte) {
	for i := 0; i < len(p); {
		b := p[i]
		i++
		if t.st == stGround && t.utfNeed == 0 {
			if b >= 0x20 && b < 0x7f {
				if n := t.asciiRun(p[i-1:]); n > 0 {
					i += n - 1
					continue
				}
				t.print(rune(b))
				continue
			}
			// a whole, well-formed UTF-8 sequence is printed at once, without
			// the byte-at-a-time decoder: it accepts exactly the sequences
			// that decoder does (Unicode table 3-7), and a print leaves the
			// pending run open; anything else (an ill-formed or cut sequence)
			// goes to feed, which settles it as before
			if b >= 0xc2 {
				if r, n := utf8.DecodeRune(p[i-1:]); n > 1 {
					i += n - 1
					t.printUnicode(r)
					continue
				}
			}
			// a whole CSI sequence is parsed and run at once (csiRun); one it
			// cannot take is read a byte at a time from this ESC, as before
			if b == 0x1b {
				if n := t.csiRun(p[i-1:]); n > 0 {
					i += n - 1
					continue
				}
			}
		}
		t.feed(b)
	}
	t.flushRun()
}

// csiRun parses and runs the CSI sequence at the start of p (ESC [ ... final)
// when p holds all of it and it holds nothing but an optional leading private
// marker, digits and separators; it returns its length. It returns 0, having
// run nothing, when p ends first or the sequence holds any other byte (an
// intermediate, a control, DEL, a second marker, a byte above 0x7e): the
// byte-at-a-time parser then reads it from the ESC, as before. On success it
// leaves what that parser leaves after the same bytes, settling the run where
// feed(ESC) would. What it writes into params and seps before giving up is
// never read: ESC [ starts over at nparams 0, and a parameter is zeroed
// before its first digit.
func (t *Term) csiRun(p []byte) int {
	if !bytes.HasPrefix(p, csiIntro) {
		return 0
	}
	var priv byte
	n, have := 0, false
	for i := 2; i < len(p); i++ {
		b := p[i]
		switch {
		case b >= 0x3c && b <= 0x3f && i == 2:
			priv = b
		case b >= '0' && b <= '9':
			if n == 0 {
				t.params[0], t.seps[0], n = 0, 0, 1
			}
			have = true
			// a parameter never exceeds 65535, so v*10 cannot overflow
			t.params[n-1] = min(t.params[n-1]*10+int(b-'0'), 65535)
		case b == ';' || b == ':':
			if n == 0 {
				t.params[0], t.seps[0], n = 0, 0, 1
			}
			if n < maxParams {
				t.params[n], t.seps[n] = 0, b
				n++
			}
			have = true
		case b >= 0x40 && b <= 0x7e:
			t.flushRun()
			t.st = stCSI // what a reply handler writing back would see
			t.priv, t.inter, t.nparams, t.haveNum = priv, 0, n, have
			t.csi(b)
			t.st = stGround
			t.csiTaken++
			return i + 1
		default:
			return 0
		}
	}
	return 0
}

// csiIntro is what starts a CSI sequence: ESC [.
var csiIntro = []byte{0x1b, '['}

// asciiRun prints the leading printable ASCII bytes of p that fit on the
// current row, straight into the pending run, and returns how many it took
// (0: the caller prints p[0] the long way). It stops before a cell that holds
// half of a wide character, a pending wrap, insert mode or the DEC graphics
// set, which print handles. What it settles is what printRun settles, per
// character, for the same cells.
func (t *Term) asciiRun(p []byte) int {
	if t.perCell || t.wrap || t.insert || t.charsets[t.gl] == '0' {
		return 0
	}
	row, x := t.g[t.y], t.x
	n := min(len(p), t.cols-x)
	fg, bg, a := t.p.fg, t.p.bg, t.p.a
	i, lo, hi := 0, 0, 0
	for ; i < n; i++ {
		b := p[i]
		c := &row[x+i]
		if b < 0x20 || b >= 0x7f || c.Wide != 0 {
			break
		}
		if nc := (Cell{R: rune(b), FG: fg, BG: bg, A: a}); *c != nc {
			if hi == 0 {
				lo = x + i
			}
			hi = x + i + 1
			*c = nc
		}
	}
	if i == 0 {
		return 0
	}
	if t.runN == 0 {
		t.runY, t.runLo, t.runDlo, t.runDhi = t.y, x, 0, 0
	}
	t.runHi = x + i
	t.runN += i
	if hi > 0 {
		if t.runDhi == t.runDlo {
			t.runDlo = lo
		}
		t.runDhi = hi
	}
	t.last = rune(p[i-1])
	t.work += uint64(i)
	t.asciiTaken += uint64(i)
	t.x += i
	if t.x >= t.cols {
		t.x = t.cols - 1
		t.wrap = true
	}
	return i
}

// WriteString is Write for a string.
func (t *Term) WriteString(s string) {
	before := t.look()
	t.feedString(s)
	if t.look() != before {
		t.ver++
	}
}

// feedString stays a byte at a time, without the whole-sequence paths of
// feedAll: the tests use it as their oracle.
func (t *Term) feedString(s string) {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if t.st == stGround && t.utfNeed == 0 && b >= 0x20 && b < 0x7f {
			t.print(rune(b))
			continue
		}
		t.feed(b)
	}
	t.flushRun()
}

func (t *Term) feed(b byte) {
	if t.utfNeed > 0 {
		if b >= t.utfLo && b <= t.utfHi {
			t.utf = t.utf<<6 | rune(b&0x3f)
			t.utfNeed--
			t.utfLo, t.utfHi = 0x80, 0xBF
			if t.utfNeed == 0 {
				t.printUnicode(t.utf)
			}
			return
		}
		// a sequence cut short: one replacement character, then b afresh
		t.utfNeed = 0
		t.printUnicode(utf8.RuneError)
	}
	t.flushRun() // anything but a print may move, scroll or read what the run wrote
	switch t.st {
	case stOSC, stString:
		switch {
		case b == 0x1b:
			t.st = stStrEsc
		case b == 0x07 && t.st == stOSC:
			t.st = stGround
		case b == 0x18 || b == 0x1a:
			t.st = stGround
		}
		return
	case stStrEsc:
		if b == '\\' {
			t.st = stGround
			return
		}
		t.st = stEsc
		t.escape(b)
		return
	}
	switch {
	case b == 0x1b:
		t.st = stEsc
		t.inter = 0
	case b == 0x18 || b == 0x1a:
		t.st = stGround
	case b < 0x20:
		t.control(b)
	case b == 0x7f:
	case b >= 0x80 && t.st != stGround:
		// not part of a sequence: abandon it and read b as text
		t.st = stGround
		t.feed(b)
	default:
		switch t.st {
		case stGround:
			t.ground(b)
		case stEsc:
			t.escape(b)
		case stEscInter:
			if b >= 0x20 && b <= 0x2f {
				return
			}
			t.escInter(b)
		case stCSI:
			t.csiParam(b)
		case stCSIInter:
			if b >= 0x20 && b <= 0x2f {
				t.inter = b
			} else if b >= 0x40 && b <= 0x7e {
				t.csi(b)
				t.st = stGround
			} else {
				t.st = stCSIIgnore
			}
		case stCSIIgnore:
			if b >= 0x40 && b <= 0x7e {
				t.st = stGround
			}
		}
	}
}

func (t *Term) ground(b byte) {
	switch {
	case b < 0x80:
		t.print(rune(b))
	case b >= 0xC2 && b <= 0xDF:
		t.utf, t.utfNeed, t.utfLo, t.utfHi = rune(b&0x1f), 1, 0x80, 0xBF
	case b >= 0xE0 && b <= 0xEF:
		// Unicode table 3-7: the second byte's range excludes overlong
		// forms (E0) and surrogates (ED); an invalid byte ends the
		// maximal subpart, so E0 80 80 is three U+FFFD.
		t.utf, t.utfNeed, t.utfLo, t.utfHi = rune(b&0x0f), 2, 0x80, 0xBF
		if b == 0xE0 {
			t.utfLo = 0xA0
		} else if b == 0xED {
			t.utfHi = 0x9F
		}
	case b >= 0xF0 && b <= 0xF4:
		t.utf, t.utfNeed, t.utfLo, t.utfHi = rune(b&0x07), 3, 0x80, 0xBF
		if b == 0xF0 {
			t.utfLo = 0x90
		} else if b == 0xF4 {
			t.utfHi = 0x8F
		}
	default:
		t.printUnicode(utf8.RuneError)
	}
}

func (t *Term) control(b byte) {
	switch b {
	case 0x08:
		if t.x > 0 {
			t.x--
		}
		t.wrap = false
	case 0x09:
		t.tab(1)
	case 0x0a, 0x0b, 0x0c:
		t.index()
		if t.lnm {
			t.x = 0
		}
	case 0x0d:
		t.x, t.wrap = 0, false
	case 0x0e:
		t.gl = 1
	case 0x0f:
		t.gl = 0
	}
}

func (t *Term) tab(n int) {
	for ; n > 0; n-- {
		x := t.x + 1
		for x < t.cols-1 && !t.tabs[x] {
			x++
		}
		t.x = min(x, t.cols-1)
	}
	t.wrap = false
}

func (t *Term) backTab(n int) {
	for ; n > 0; n-- {
		x := t.x - 1
		for x > 0 && !t.tabs[x] {
			x--
		}
		t.x = max(x, 0)
	}
	t.wrap = false
}

func (t *Term) escape(b byte) {
	switch {
	case b >= 0x20 && b <= 0x2f:
		t.inter = b
		t.st = stEscInter
		return
	case b == '[':
		t.st = stCSI
		t.priv, t.inter, t.nparams, t.haveNum = 0, 0, 0, false
		return
	case b == ']':
		t.st = stOSC
		return
	case b == 'P' || b == 'X' || b == '^' || b == '_':
		t.st = stString
		return
	case b == 0x1b:
		return
	}
	t.st = stGround
	switch b {
	case '7':
		t.saveCursor()
	case '8':
		t.restoreCursor()
	case 'c':
		t.reset()
		// reset blanked every cell of both screens; markAll counted the rows.
		t.work += 2 * uint64(t.cols) * uint64(t.rows)
	case '=':
		t.modes |= ModeKeypad
	case '>':
		t.modes &^= ModeKeypad
	case 'D':
		t.index()
	case 'E':
		t.x, t.wrap = 0, false
		t.index()
	case 'M':
		t.reverseIndex()
	case 'H':
		t.tabs[t.x] = true
	}
}

func (t *Term) escInter(b byte) {
	t.st = stGround
	if b < 0x30 || b > 0x7e {
		return
	}
	switch t.inter {
	case '(', ')':
		set := byte('B')
		if b == '0' {
			set = '0'
		}
		t.charsets[t.inter-'('] = set
	}
}

func (t *Term) csiParam(b byte) {
	switch {
	case b >= '0' && b <= '9':
		t.num()
		i := t.nparams - 1
		if t.params[i] < 65535 {
			t.params[i] = min(t.params[i]*10+int(b-'0'), 65535)
		}
	case b == ';' || b == ':':
		t.num()
		if t.nparams < maxParams {
			t.params[t.nparams], t.seps[t.nparams] = 0, b
			t.nparams++
		}
		t.haveNum = true
	case b >= 0x3c && b <= 0x3f:
		if t.nparams == 0 && !t.haveNum && t.priv == 0 {
			t.priv = b
		} else {
			t.st = stCSIIgnore
		}
	case b >= 0x20 && b <= 0x2f:
		t.inter = b
		t.st = stCSIInter
	case b >= 0x40 && b <= 0x7e:
		t.csi(b)
		t.st = stGround
	}
}

// num makes sure the current parameter exists.
func (t *Term) num() {
	if t.nparams == 0 {
		t.params[0], t.seps[0] = 0, 0
		t.nparams = 1
	}
	t.haveNum = true
}

// p is parameter i, or def when it is missing or 0.
func (t *Term) p1(i, def int) int {
	if i < t.nparams && t.params[i] > 0 {
		return t.params[i]
	}
	return def
}

// raw is parameter i, 0 when missing.
func (t *Term) raw(i int) int {
	if i < t.nparams {
		return t.params[i]
	}
	return 0
}

func (t *Term) csi(final byte) {
	if t.query(final) {
		return
	}
	if t.inter != 0 {
		return
	}
	if t.priv != 0 {
		if t.priv == '?' && (final == 'h' || final == 'l') {
			for i := 0; i < max(t.nparams, 1); i++ {
				t.setMode(t.raw(i), final == 'h')
			}
		}
		return
	}
	switch final {
	case 'c':
		if t.raw(0) == 0 {
			t.answer("\x1b[?62;22c")
		}
	case 'n':
		switch t.raw(0) {
		case 5:
			t.answer("\x1b[0n")
		case 6:
			row := t.y
			if t.origin {
				row -= t.top
			}
			t.answer("\x1b[" + itoa(row+1) + ";" + itoa(t.x+1) + "R")
		}
	case '@':
		t.insertChars(t.p1(0, 1))
	case 'A':
		t.moveY(-t.p1(0, 1))
	case 'B', 'e':
		t.moveY(t.p1(0, 1))
	case 'C', 'a':
		t.moveX(t.p1(0, 1))
	case 'D':
		t.moveX(-t.p1(0, 1))
	case 'E':
		t.moveY(t.p1(0, 1))
		t.x = 0
	case 'F':
		t.moveY(-t.p1(0, 1))
		t.x = 0
	case 'G', '`':
		t.x, t.wrap = min(t.p1(0, 1), t.cols)-1, false
	case 'H', 'f':
		t.setPos(t.p1(0, 1), t.p1(1, 1))
	case 'I':
		t.tab(t.p1(0, 1))
	case 'J':
		t.eraseDisplay(t.raw(0))
	case 'K':
		t.eraseLine(t.raw(0))
	case 'L':
		t.insertLines(t.p1(0, 1))
	case 'M':
		t.deleteLines(t.p1(0, 1))
	case 'P':
		t.deleteChars(t.p1(0, 1))
	case 'S':
		t.scrollOut(t.p1(0, 1))
		t.scrollUp(t.top, t.bot, t.p1(0, 1))
	case 'T', '^':
		t.scrollDown(t.top, t.bot, t.p1(0, 1))
	case 'X':
		n := min(t.p1(0, 1), t.cols-t.x)
		t.fill(t.y, t.x, t.x+n)
	case 'Z':
		t.backTab(t.p1(0, 1))
	case 'b':
		if t.last != 0 {
			for n := min(t.p1(0, 1), t.cols); n > 0; n-- {
				t.print(t.last)
			}
		}
	case 'd':
		row := min(t.p1(0, 1), t.rows) - 1
		if t.origin {
			row = min(t.top+row, t.bot)
		}
		t.y, t.wrap = row, false
	case 'g':
		switch t.raw(0) {
		case 0:
			t.tabs[t.x] = false
		case 3:
			clear(t.tabs)
		}
	case 'h', 'l':
		for i := 0; i < max(t.nparams, 1); i++ {
			if t.raw(i) == 4 {
				t.insert = final == 'h'
			}
			if t.raw(i) == 20 {
				t.lnm = final == 'h'
			}
		}
	case 'm':
		t.sgr()
	case 'r':
		top, bot := t.p1(0, 1)-1, t.p1(1, t.rows)-1
		if bot >= t.rows {
			bot = t.rows - 1
		}
		if top < bot {
			t.top, t.bot = top, bot
			t.setPos(1, 1)
		}
	case 's':
		t.saveCursor()
	case 'u':
		t.restoreCursor()
	}
}

func (t *Term) setMode(n int, on bool) {
	switch n {
	case 6:
		t.origin = on
		t.setPos(1, 1)
	case 7:
		t.autowrap = on
	case 25:
		t.cursorOn = on
	case 1, 66, 1000, 1002, 1003, 1004, 1006, 2004, 2026:
		bit := modeBit(n)
		if n == 1000 || n == 1002 || n == 1003 {
			t.modes &^= ModeMouseX10 | ModeMouseDrag | ModeMouseAny
		}
		if on {
			t.modes |= bit
		} else {
			t.modes &^= bit
		}
	case 47, 1047, 1049:
		if on == t.useAlt {
			return
		}
		t.ClearSelection() // it belongs to the screen it was made on
		t.epoch++
		if on {
			if n == 1049 {
				t.saveCursor()
			}
			t.useAlt, t.g = true, t.alt
			if n != 47 {
				t.clearGrid(t.alt)
			}
		} else {
			if n == 1047 {
				t.clearGrid(t.alt)
			}
			t.useAlt, t.g = false, t.main
			if n == 1049 {
				t.restoreCursor()
			}
		}
		t.markAll()
	}
}

func (t *Term) clearGrid(g [][]Cell) {
	for _, row := range g {
		for i := range row {
			row[i] = Cell{R: ' '}
		}
	}
	t.work += uint64(t.cols * t.rows)
}

func (t *Term) saved() *savedCursor {
	if t.useAlt {
		return &t.savedAlt
	}
	return &t.savedMain
}

func (t *Term) saveCursor() {
	*t.saved() = savedCursor{t.x, t.y, t.wrap, t.p, t.charsets, t.gl, t.origin}
}

func (t *Term) restoreCursor() {
	s := t.saved()
	t.x, t.y, t.wrap, t.p, t.charsets, t.gl, t.origin = min(s.x, t.cols-1), min(s.y, t.rows-1), s.wrap, s.p, s.charsets, s.gl, s.origin
}

func (t *Term) setPos(row, col int) {
	row, col = min(row, t.rows)-1, min(col, t.cols)-1
	if t.origin {
		row = min(t.top+row, t.bot)
	}
	t.y, t.x, t.wrap = row, col, false
}

func (t *Term) moveX(n int) {
	t.x = min(max(t.x+n, 0), t.cols-1)
	t.wrap = false
}

// moveY moves the cursor, and stops at the margin it is inside of.
func (t *Term) moveY(n int) {
	lo, hi := 0, t.rows-1
	if t.y >= t.top && t.y <= t.bot {
		lo, hi = t.top, t.bot
	}
	t.y = min(max(t.y+n, lo), hi)
	t.wrap = false
}

// index is a line feed: down one line, scrolling at the bottom margin.
func (t *Term) index() {
	t.wrap = false
	if t.y == t.bot {
		t.scrollOut(1)
		t.scrollUp(t.top, t.bot, 1)
	} else if t.y < t.rows-1 {
		t.y++
	}
}

func (t *Term) reverseIndex() {
	t.wrap = false
	if t.y == t.top {
		t.scrollDown(t.top, t.bot, 1)
	} else if t.y > 0 {
		t.y--
	}
}

func (t *Term) blank() Cell { return Cell{R: ' ', BG: t.p.bg} }

// fill blanks cells [x0, x1) of row y with the pen's background.
func (t *Term) fill(y, x0, x1 int) {
	if x0 >= x1 {
		return
	}
	row := t.g[y]
	// erasing half of a wide character erases the other half too
	if x0 > 0 && row[x0].Wide == 2 {
		x0--
	}
	if x1 < t.cols && row[x1].Wide == 2 {
		x1++
	}
	b := t.blank()
	same := true
	for x := x0; x < x1; x++ {
		same = same && row[x] == b
		row[x] = b
	}
	if x1 == t.cols {
		t.wraps()[y] = false // what the row continued into is gone
	}
	if same {
		t.rewrote(y, x0, x1) // blanks over blanks: no damage
	} else {
		t.mark(y, x0, x1)
	}
	t.work += uint64(x1 - x0)
}

func (t *Term) eraseDisplay(mode int) {
	switch mode {
	case 0:
		t.fill(t.y, t.x, t.cols)
		for y := t.y + 1; y < t.rows; y++ {
			t.fill(y, 0, t.cols)
		}
	case 1:
		for y := 0; y < t.y; y++ {
			t.fill(y, 0, t.cols)
		}
		t.fill(t.y, 0, t.x+1)
	case 2:
		for y := 0; y < t.rows; y++ {
			t.fill(y, 0, t.cols)
		}
	case 3:
		t.ClearScrollback()
	}
}

func (t *Term) eraseLine(mode int) {
	switch mode {
	case 0:
		t.fill(t.y, t.x, t.cols)
	case 1:
		t.fill(t.y, 0, t.x+1)
	case 2:
		t.fill(t.y, 0, t.cols)
	}
}

// scrollOut hands the n top rows to scrollback before the scroll region
// scrolls up by n: only a region that starts at the top of the main screen
// produces history (ghostty, Terminal.index).
func (t *Term) scrollOut(n int) {
	if t.top == 0 && !t.useAlt {
		if t.bot < t.rows-1 {
			// the rows below the region keep their place on the screen but not
			// their line number: the selection cannot follow them
			t.ClearSelection()
		} else {
			t.selKeep = true // scrollUp moves every line without changing it
		}
		t.pushScrollback(min(n, t.bot+1))
	}
}

// wraps is the wrap flags of the screen in use.
func (t *Term) wraps() []bool {
	if t.useAlt {
		return t.wrapAlt
	}
	return t.wrapMain
}

// scrolled records a scroll of rows top..bot: every row moved when they are
// the whole screen, which is Full damage, as Ghostty redraws all when its
// viewport moves (render.zig); inside margins only the region's rows are
// marked, whole, by the caller.
func (t *Term) scrolled(top, bot int) {
	if top == 0 && bot == t.rows-1 {
		t.markAll()
	}
}

func (t *Term) scrollUp(top, bot, n int) {
	n = min(n, bot-top+1)
	t.scrolled(top, bot)
	w := t.wraps()
	// Move the row slices, not the cells: rotating rows top..bot left by n
	// leaves the n scrolled-out rows at the bottom, to be blanked below.
	// The blanked rows are damaged by what they showed before the scroll,
	// exactly as filling them in place would (blanks over blanks is no
	// damage), so that is judged before the rows move.
	// Under Full damage mark and rewrote do the same (mark returns before its
	// span), so the rows are compared only when the damage is not Full: a
	// scroll of the whole screen, the common case, made it Full above.
	b := t.blank()
	for y := bot - n + 1; y <= bot; y++ {
		if t.full || rowIs(t.g[y], b) {
			t.rewrote(y, 0, t.cols)
		} else {
			t.mark(y, 0, t.cols)
		}
	}
	rows := t.g[top : bot+1]
	t.rowTmp = append(t.rowTmp[:0], rows[:n]...)
	copy(rows, rows[n:])
	copy(rows[len(rows)-n:], t.rowTmp)
	clear(t.rowTmp)
	copy(w[top:bot-n+1], w[top+n:bot+1])
	t.markRows(top, bot-n+1)
	for y := bot - n + 1; y <= bot; y++ {
		blankRow(t.g[y], b)
		w[y] = false
		t.work += uint64(t.cols)
	}
	t.selKeep = false
	t.work += uint64((bot - top + 1) * t.cols)
}

// scrollDown moves the row slices too, rotating rows top..bot right by n. The
// n rows it blanks at the top are damaged by what they showed before the
// scroll, as fill(y, 0, cols) on them would judge it: that is read before the
// rows move, and recorded in the order fill recorded it, after markRows.
func (t *Term) scrollDown(top, bot, n int) {
	n = min(n, bot-top+1)
	t.scrolled(top, bot)
	w := t.wraps()
	b := t.blank()
	rows := t.g[top : bot+1]
	same := t.sameTmp[:0]
	for _, row := range rows[:n] {
		same = append(same, t.full || rowIs(row, b))
	}
	t.sameTmp = same
	t.rowTmp = append(t.rowTmp[:0], rows[len(rows)-n:]...)
	copy(rows[n:], rows[:len(rows)-n])
	copy(rows, t.rowTmp)
	clear(t.rowTmp)
	copy(w[top+n:bot+1], w[top:bot-n+1])
	t.markRows(top+n, bot+1)
	for i, s := range same {
		y := top + i
		blankRow(t.g[y], b)
		w[y] = false // what the row continued into is gone
		if s {
			t.rewrote(y, 0, t.cols) // blanks over blanks: no damage
		} else {
			t.mark(y, 0, t.cols)
		}
		t.work += uint64(t.cols)
	}
	t.work += uint64((bot - top + 1) * t.cols)
}

// rowIs reports whether every cell of row is c.
func rowIs(row []Cell, c Cell) bool {
	for _, x := range row {
		if x != c {
			return false
		}
	}
	return true
}

// blankRow sets every cell of row to b, by doubling copies (a memmove each)
// rather than a store per cell.
func blankRow(row []Cell, b Cell) {
	if len(row) == 0 {
		return
	}
	row[0] = b
	for i := 1; i < len(row); i *= 2 {
		copy(row[i:], row[:i])
	}
}

func (t *Term) insertLines(n int) {
	if t.y < t.top || t.y > t.bot {
		return
	}
	t.scrollDown(t.y, t.bot, n)
	t.x, t.wrap = 0, false
}

func (t *Term) deleteLines(n int) {
	if t.y < t.top || t.y > t.bot {
		return
	}
	t.scrollUp(t.y, t.bot, n)
	t.x, t.wrap = 0, false
}

// splitWide blanks both halves of the wide character whose tail is at column
// x of row y, which a shift starting at x would cut in two; it reports
// whether there was one. The caller marks the damage, column x-1 included.
func (t *Term) splitWide(y, x int) bool {
	row := t.g[y]
	if x <= 0 || x >= t.cols || row[x].Wide != 2 {
		return false
	}
	row[x-1] = Cell{R: ' ', BG: row[x-1].BG}
	row[x] = Cell{R: ' ', BG: row[x].BG}
	return true
}

// shiftRight moves cells [x, cols-n) of row y n columns right and blanks
// [x, x+n), first breaking the wide characters the cursor or the right edge
// would cut. It returns the first column it changed; the shift changes every
// column from there to the edge.
func (t *Term) shiftRight(y, x, n int) int {
	x0 := x
	if t.splitWide(y, x) {
		x0--
	}
	t.splitWide(y, t.cols-n) // a wide character pushed half off the edge
	row := t.g[y]
	copy(row[x+n:], row[x:t.cols-n])
	b := t.blank()
	for i := x; i < x+n; i++ {
		row[i] = b
	}
	t.work += uint64(t.cols - x)
	return x0
}

func (t *Term) insertChars(n int) {
	n = min(n, t.cols-t.x)
	t.mark(t.y, t.shiftRight(t.y, t.x, n), t.cols)
	if t.x+n == t.cols {
		t.wraps()[t.y] = false // the row's end is blank: it no longer continues
	}
	t.wrap = false
}

func (t *Term) deleteChars(n int) {
	n = min(n, t.cols-t.x)
	x0 := t.x
	if t.splitWide(t.y, t.x) {
		x0--
	}
	t.splitWide(t.y, t.x+n) // a wide character the deletion ends inside
	row := t.g[t.y]
	// The row stops continuing below, so its spacer head, which exists only
	// at the end of a continued row, becomes an ordinary blank before the
	// shift carries it into the middle of the row.
	if row[t.cols-1].Wide == spacerHead {
		row[t.cols-1].Wide = 0
	}
	copy(row[t.x:], row[t.x+n:])
	// the vacated cells hold stale copies, so no widening fill here
	b := t.blank()
	for x := t.cols - n; x < t.cols; x++ {
		row[x] = b
	}
	t.wraps()[t.y] = false // the row's end is blank: it no longer continues
	t.mark(t.y, x0, t.cols)
	t.work += uint64(t.cols - t.x)
	t.wrap = false
}

// decGraphics is the DEC special graphics set, 0x5f..0x7e.
var decGraphics = [...]rune{
	' ', '◆', '▒', '␉', '␌', '␍', '␊', '°', '±', '␤', '␋', '┘', '┐', '┌', '└', '┼',
	'⎺', '⎻', '─', '⎼', '⎽', '├', '┤', '┴', '┬', '│', '≤', '≥', 'π', '≠', '£', '·',
}

func (t *Term) print(r rune) {
	if r >= 0x5f && r <= 0x7e && t.charsets[t.gl] == '0' {
		r = decGraphics[r-0x5f]
	}
	t.printUnicode(r)
}

func (t *Term) printUnicode(r rune) {
	if r >= 0x80 && r < 0xa0 {
		return
	}
	w := 1
	if r < 0x20 || r >= 0x7f { // the printable ASCII range is certainly one column
		w = cellWidth(r)
	}
	if w == 0 {
		return
	}
	t.last = r
	if w == 2 && t.cols < 2 {
		// a one-column screen has no room for a wide character in any mode:
		// a blank narrow cell in the pen takes its place and the wrap is
		// pending, as in Ghostty (Terminal.print); t.last keeps the character
		r, w = ' ', 1
	}
	if t.printRun(r, w) {
		return
	}
	t.flushRun()
	if t.wrap {
		t.wrap = false
		if t.autowrap {
			t.x = 0
			t.wraps()[t.y] = true
			t.index()
		}
	}
	if t.x+w > t.cols {
		if !t.autowrap {
			// no room and no wrap: the character is not printed and the
			// cursor stays, as in xterm and Ghostty (Terminal.print)
			return
		}
		// a wide character that does not fit goes to the next line
		t.fill(t.y, t.x, t.cols)
		t.g[t.y][t.cols-1].Wide = spacerHead
		t.mark(t.y, t.cols-1, t.cols) // fill leaves the span of a blank row clean
		t.wraps()[t.y] = true
		t.x = 0
		t.index()
		if t.x+w > t.cols {
			return
		}
	}
	row := t.g[t.y]
	x0, x1 := t.x, t.x+w // the columns this character changes
	c := Cell{R: r, FG: t.p.fg, BG: t.p.bg, A: t.p.a}
	tail := Cell{FG: t.p.fg, BG: t.p.bg, A: t.p.a, Wide: 2}
	if w == 2 {
		c.Wide = 1
	}
	if !t.insert && row[t.x] == c && (w == 1 || row[t.x+1] == tail) {
		// the cells already hold this character: nothing changes, so no damage
		// (the selection and the version still see a write, as before)
		t.rewrote(t.y, x0, x1)
		t.advance(w)
		return
	}
	if t.insert {
		x0, x1 = t.shiftRight(t.y, t.x, w), t.cols
	}
	// overwriting half of a wide character blanks the other half
	if row[t.x].Wide == 2 && t.x > 0 {
		row[t.x-1] = Cell{R: ' ', BG: row[t.x-1].BG}
		x0 = t.x - 1
	}
	if row[t.x].Wide == 1 && t.x+1 < t.cols {
		row[t.x+1] = Cell{R: ' ', BG: row[t.x+1].BG}
		x1 = max(x1, t.x+2)
	}
	if w == 2 {
		if t.x+2 < t.cols && row[t.x+1].Wide == 1 {
			row[t.x+2] = Cell{R: ' ', BG: row[t.x+2].BG}
			x1 = max(x1, t.x+3)
		}
		row[t.x] = c
		row[t.x+1] = tail
	} else {
		row[t.x] = c
	}
	t.mark(t.y, x0, x1)
	t.advance(w)
}

// printRun prints r (w columns wide) when nothing but the cell itself has to
// change: no pending wrap, no insert mode, no wide character to split, and the
// character fits. It records the damage, the selection touch and the Version
// bump in the pending run instead of one call each (flushRun settles them), and
// reports whether it printed. A cell that already holds the character is no
// damage, as before.
func (t *Term) printRun(r rune, w int) bool {
	if t.perCell || t.wrap || t.insert || t.x+w > t.cols {
		return false
	}
	row, x := t.g[t.y], t.x
	if row[x].Wide != 0 || w == 2 && x+2 < t.cols && row[x+1].Wide == 1 {
		return false
	}
	c := Cell{R: r, FG: t.p.fg, BG: t.p.bg, A: t.p.a}
	same := true
	if w == 2 {
		c.Wide = 1
		tail := Cell{FG: t.p.fg, BG: t.p.bg, A: t.p.a, Wide: 2}
		if row[x] != c || row[x+1] != tail {
			same = false
			row[x], row[x+1] = c, tail
		}
	} else if row[x] != c {
		same = false
		row[x] = c
	}
	// a pending run always ends at the cursor: whatever moves the cursor
	// (a control, a wrap, the fallback path) flushes the run first
	if t.runN == 0 {
		t.runY, t.runLo, t.runDlo, t.runDhi = t.y, x, 0, 0
	}
	t.runHi = x + w
	t.runN++
	if !same {
		if t.runDhi == t.runDlo {
			t.runDlo = x
		}
		t.runDhi = x + w
	}
	t.advance(w)
	return true
}

// flushRun settles the run printRun has gathered: one selection touch over the
// columns it wrote, the Version bump of each character, and one damage span for
// the cells that changed. It is what a call to mark or rewrote per character
// would have done, in the same state, because nothing else touches the screen
// while a run is pending: feed, the end of a Write and every print that printRun
// refuses settle it first.
func (t *Term) flushRun() {
	n := t.runN
	if n == 0 {
		return
	}
	t.runN = 0
	t.selTouch(t.runY, t.runLo, t.runHi)
	t.ver += uint64(n)
	if t.runDhi == t.runDlo || t.full {
		return
	}
	if t.ViewOffset() > 0 {
		t.markAll()
		return
	}
	s := &t.dirty[t.runY]
	if s.hi == s.lo {
		s.lo, s.hi = uint16(t.runDlo), uint16(t.runDhi)
		return
	}
	s.lo, s.hi = min(s.lo, uint16(t.runDlo)), max(s.hi, uint16(t.runDhi))
}

// advance moves the cursor past a character w columns wide it has printed, and
// arms the wrap when that was the last column.
func (t *Term) advance(w int) {
	t.work++
	t.x += w
	if t.x >= t.cols {
		t.x = t.cols - 1
		t.wrap = true
	}
}

func (t *Term) sgr() {
	n := max(t.nparams, 1)
	for i := 0; i < n; {
		v := t.raw(i)
		// the end of this parameter's colon group
		j := i + 1
		for j < t.nparams && t.seps[j] == ':' {
			j++
		}
		switch {
		case v == 0:
			t.p = pen{}
		case v == 1:
			t.p.a |= Bold
		case v == 2:
			t.p.a |= Faint
		case v == 3:
			t.p.a |= Italic
		case v == 4:
			if j > i+1 && t.params[i+1] == 0 {
				t.p.a &^= Underline
			} else {
				t.p.a |= Underline
			}
		case v == 5 || v == 6:
			t.p.a |= Blink
		case v == 7:
			t.p.a |= Inverse
		case v == 8:
			t.p.a |= Hidden
		case v == 9:
			t.p.a |= Strike
		case v == 21:
			t.p.a |= Underline
		case v == 22:
			t.p.a &^= Bold | Faint
		case v == 23:
			t.p.a &^= Italic
		case v == 24:
			t.p.a &^= Underline
		case v == 25:
			t.p.a &^= Blink
		case v == 27:
			t.p.a &^= Inverse
		case v == 28:
			t.p.a &^= Hidden
		case v == 29:
			t.p.a &^= Strike
		case v >= 30 && v <= 37:
			t.p.fg = Indexed(v - 30)
		case v == 39:
			t.p.fg = 0
		case v >= 40 && v <= 47:
			t.p.bg = Indexed(v - 40)
		case v == 49:
			t.p.bg = 0
		case v >= 90 && v <= 97:
			t.p.fg = Indexed(v - 90 + 8)
		case v >= 100 && v <= 107:
			t.p.bg = Indexed(v - 100 + 8)
		case v == 38 || v == 48:
			var c Color
			var ok bool
			if j > i+1 { // 38:5:n and 38:2:[cs]:r:g:b
				c, ok = extColor(t.params[i+1 : j])
			} else { // 38;5;n and 38;2;r;g;b
				switch t.raw(i + 1) {
				case 5:
					c, ok = extColor(t.params[i+1 : min(i+3, t.nparams)])
					j = min(i+3, t.nparams)
				case 2:
					c, ok = extColor(t.params[i+1 : min(i+5, t.nparams)])
					j = min(i+5, t.nparams)
				default:
					j = t.nparams
				}
			}
			if ok {
				if v == 38 {
					t.p.fg = c
				} else {
					t.p.bg = c
				}
			}
		}
		i = j
	}
}

// extColor reads what follows 38 or 48: 5 n, 2 r g b, or 2 cs r g b (the colour
// space is ignored).
func extColor(s []int) (Color, bool) {
	if len(s) == 0 {
		return 0, false
	}
	switch s[0] {
	case 5:
		if len(s) >= 2 && s[1] <= 255 {
			return Indexed(s[1]), true
		}
	case 2:
		if len(s) >= 5 {
			s = s[2:]
		} else {
			s = s[1:]
		}
		if len(s) >= 3 && s[0] <= 255 && s[1] <= 255 && s[2] <= 255 {
			return RGB(uint8(s[0]), uint8(s[1]), uint8(s[2])), true
		}
	}
	return 0, false
}

// Width is the number of columns r takes: 0 for a control or a combining mark,
// 2 for a wide (East Asian Wide or Fullwidth, or an emoji) character, 1
// otherwise.
func Width(r rune) int {
	switch {
	case r < 0x20 || r == 0x7f:
		return 0
	case r < 0xad:
		return 1
	case unicode.Is(unicode.Cf, r):
		// A format character shows nothing (bidi marks, joiners, tags, ...),
		// except the few that Ghostty gives width 1
		// (src/build/uucode_config.zig:119-122, via uucode's wcwidth_standalone
		// in components.zig): U+00AD, the soft hyphen, which IS
		// Default_Ignorable_Code_Point but is a uucode wcwidth exception (width
		// 1, as terminals draw it); the Prepend code points (the prepended
		// concatenation marks), kept at their standalone width 1; and the
		// interlinear annotation marks and the Egyptian format controls, which
		// are not ignorable.
		if r == 0xad || r >= 0x600 && r <= 0x605 || r == 0x6dd || r == 0x70f ||
			r == 0x890 || r == 0x891 || r == 0x8e2 || r == 0x110bd || r == 0x110cd ||
			r >= 0xfff9 && r <= 0xfffb || r >= 0x13430 && r <= 0x1343f {
			return 1
		}
		return 0
	case r < 0x300:
		return 1
	case r >= 0x300 && r <= 0x36f, r >= 0x200b && r <= 0x200f, r >= 0x20d0 && r <= 0x20ff,
		r >= 0xfe00 && r <= 0xfe0f, r >= 0xfe20 && r <= 0xfe2f, r == 0xfeff, r >= 0x2028 && r <= 0x202e:
		return 0
	case r >= 0x1100 && r <= 0x115f, r >= 0x2e80 && r <= 0x303e, r >= 0x3041 && r <= 0x33ff,
		r >= 0x3400 && r <= 0x4dbf, r >= 0x4e00 && r <= 0xa4cf, r >= 0xa960 && r <= 0xa97f,
		r >= 0xac00 && r <= 0xd7a3, r >= 0xf900 && r <= 0xfaff, r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60, r >= 0xffe0 && r <= 0xffe6, r >= 0x1f300 && r <= 0x1f64f,
		r >= 0x1f900 && r <= 0x1f9ff, r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

// cellWidth is Width, looked up in the table generated from it
// (widthtable.go), for every rune.
func cellWidth(r rune) int {
	if uint32(r) > utf8.MaxRune {
		return Width(r)
	}
	i := int(widthBlock[r>>8])<<6 | int(r&0xff)>>2
	return int(widthBits[i]>>(uint(r&3)*2)) & 3
}

// Run is a stretch of a row in one style.
type Run struct {
	Text   string
	FG, BG Color
	A      Attr
}

// blankCell is a cell that shows nothing on the default background.
func blankCell(c Cell) bool {
	return (c.R == ' ' || c.R == 0 && c.Wide == 0) && c.BG == 0 && c.A&(Inverse|Underline|Strike) == 0
}

// Runs is row y as runs of one style, without the blank cells at its end.
func (t *Term) Runs(y int) []Run {
	if y < 0 || y >= t.rows {
		return nil
	}
	return runsOf(t.g[y])
}

func runsOf(row []Cell) []Run {
	end := len(row)
	for end > 0 && blankCell(row[end-1]) {
		end--
	}
	var runs []Run
	var cur []byte
	for x := 0; x < end; x++ {
		c := row[x]
		if c.Wide == 2 {
			continue
		}
		if len(runs) == 0 || runs[len(runs)-1].FG != c.FG || runs[len(runs)-1].BG != c.BG || runs[len(runs)-1].A != c.A {
			if len(runs) > 0 {
				runs[len(runs)-1].Text = string(cur)
			}
			cur = cur[:0]
			runs = append(runs, Run{FG: c.FG, BG: c.BG, A: c.A})
		}
		r := c.R
		if r == 0 {
			r = ' '
		}
		cur = utf8.AppendRune(cur, r)
	}
	if len(runs) > 0 {
		runs[len(runs)-1].Text = string(cur)
	}
	return runs
}
