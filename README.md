# vt

A terminal emulator as a pure model: the bytes a program wrote to a terminal
in, the screen they leave out, as cells with a character, a colour and
attributes. It imports only the standard library and writes nothing back, so a
hostile stream can change the screen and nothing else.

```sh
go get github.com/go-widgets/vt
```

## What it does

- **Parser:** the state machine of ECMA-48 clause 5.4, with the xterm subset a
  screen needs.
  - C0 controls BS HT LF VT FF CR SO SI.
  - ESC 7 8 c D E M H, and the DEC special graphics set.
  - CSI cursor movement, erase, insert/delete, scroll, tab, repeat and margins.
  - Private modes 6 7 25 47 1047 1049, and insert mode 4 (alternate screen
    included).
  - SGR with 16, 256 and direct colours, in the semicolon and colon forms.
- **Answers nothing:** no answerbacks, no title, no clipboard. OSC, DCS, APC,
  PM and SOS strings are read to their terminator and dropped. The 8-bit C1
  controls are not recognised, so UTF-8 text cannot start a sequence.
- **Bounded:** every operation is limited by the screen's size, and `Work`
  counts the cells a stream made it touch, so a caller can refuse one that does
  far more than it was given bytes.
- **Wide characters:** `Width` counts columns; CJK and emoji take two cells.
  Combining marks are dropped (a cell holds one code point). A wide character
  is never left in half: printing over, erasing, inserting or deleting through
  one half, or narrowing the screen through it, blanks both.
- **Cheap to draw:** the screen reports its own damage, in the three states of
  Ghostty's render state, and finer:
  - `Damage` is `DamageNone`, `DamagePartial` or `DamageFull` (a scroll of the
    whole screen, resize, reset, alternate screen; a scroll inside margins
    marks only the region's rows);
  - `DirtyRows` lists the changed rows, and `DirtySpan` the columns changed in
    each, so a host may redraw part of a row;
  - `ClearDamage` forgets it once the host has drawn. The cycle allocates
    nothing; `TakeDirty` lists the rows and clears in one call.
  - The cursor is not damage: a host draws it from `Cursor`.
  - Rewriting a cell with the value it already holds is not damage either:
    `Version` still moves and the selection is still cleared. A scrolled-back
    view is damaged whenever what it shows changes.
  - `Epoch` counts the switches of the screen in use (alternate screen, reset):
    compare it before and after a `Write` to know the screen was replaced.

  `Runs` turns a row into runs of equal style.

```go
t := vt.New(80, 24)
t.WriteString("\x1b[1;31mred\x1b[0m\r\n")
for y := 0; y < t.Rows(); y++ {
    for _, r := range t.Runs(y) {
        draw(r.Text, r.FG, r.BG, r.A)
    }
}
```

- **Modes and replies:** `Modes`/`Has` record DECCKM (1), keypad (66, `ESC =`/`ESC >`),
  mouse 1000/1002/1003 (mutually exclusive) and 1006, focus 1004, bracketed
  paste 2004 and synchronized output 2026; the host acts on them. `SetReply`
  receives the answers to DA1, DSR 5n/6n, DECRQM (`CSI [?] Ps $ p`) and the kitty
  flags query (`CSI ? u`, answered `0`), to be written back to the pty.
- **Keys and paste:** `Term.EncodeKey` and `EncodeText` give the xterm bytes for a
  key (SS3 under DECCKM, `CSI 1;mod X`, tilde keys, F1-F12, Alt as ESC prefix);
  `Term.EncodePaste` replaces by a space the bytes xterm refuses: NUL, BS, ENQ,
  EOT, ESC, DEL and the default terminal control characters of macOS, the BSDs
  and Linux (^C ^\ ^U ^Z ^Y ^T ^Q ^S ^W ^V ^R ^O; ones changed with `stty` are not
  known to it). It then wraps bracketed paste or maps LF to CR. Keypad-key and
  mouse-event encoders are not there yet.

- **Scrollback:** rows that scroll off the top of the main screen (not the
  alternate one, and not inside a margin region that starts below the top) go
  to a bounded history, as in ghostty's `PageList`: at most `ScrollbackLimit`
  rows (default 10000, `SetScrollbackLimit`, at most 1000000) and a 16M-cell
  budget; trailing blanks are not stored, the oldest row's buffer is reused.
  `ScrollView`/`ViewOffset` move a view into it; `ViewRuns` and `ViewCell` read
  what the view shows (a scrolled view stays on the same lines while output
  arrives). `CSI 3 J` and a reset clear it. `Resize` reflows the main screen and
  its history: wrapped rows are rejoined and re-split, wide characters stay
  whole, the cursor stays on its character, and growing taller pulls history back.

- **Selection text:** `Text(from, to Pos)` returns the text between two
  positions, both included and in either order, over the history and the live
  screen: `Pos{Line, Col}` with line 0 the oldest history line (`Lines` counts
  them; on the alternate screen, which has no history, line 0 is the top row).
  As in Ghostty's `selectionString` (unwrap and trim on), lines that autowrap
  joined are joined with nothing between, other line ends are `"\n"`, trailing
  blanks of a line and blank lines at the end are dropped (a cell is blank by
  its content, not its background), concealed (SGR 8) text is copied as blanks,
  and a wide character is written once. The cost is the cells selected plus one
  step per line; the result is cut at 16 MiB, on a character boundary.
  `ViewPos(row, col)` maps a cell of the view to its `Pos` (scrolled history or
  the alternate screen; row and col are clamped to the view).
- **Owned selection:** as in Ghostty (`Screen.zig:3024-3077`, `Terminal.zig:5817`),
  the terminal holds the selection: `SetSelection(from, to)`, `ClearSelection`,
  `Selection() (from, to, ok)` and `SelectionText`. It follows the text while
  the screen scrolls into history, and is cleared when its start leaves the
  history (Ghostty clamps instead), when a cell inside it changes, on a screen
  switch, `Resize` and a reset; every change bumps `Version`. A host must use
  it and NOT `Evicted`, a history-only counter that cannot anchor a selection
  (it grows on the alternate screen on ED 3, and does not see a top-anchored
  partial DECSTBM region move the rows below it).
  Format characters (Unicode Cf) that Ghostty ignores have width 0 and are not
  stored; the soft hyphen (Default_Ignorable, but a uucode wcwidth exception of
  width 1) and the prepended concatenation marks (U+0600-0605, U+06DD, U+070F,
  U+0890-0891, U+08E2, U+110BD, U+110CD) have width 1, as in Ghostty.
- **Version:** `Version` changes whenever a write, resize, view scroll or
  history change alters what the screen shows (a cell, the cursor, its
  visibility, a recorded mode), so a view skips a frame when it is unchanged.
- **New line mode:** `SetNewlineMode(true)`, or `CSI 20 h` (`CSI 20 l` clears
  it, DECRQM reports it, a reset clears it), makes LF, VT and FF also return the
  carriage, as Ghostty's `linefeed` mode and xterm.js's `convertEol` do; IND
  (`ESC D`) does not.

## Origin

It moved here from `internal/vt` of `github.com/go-slides/slides`, with its
history (`git subtree split`), where it renders asciicast recordings. It is a
different emulator from `toolkit/vt` in go-widgets/toolkit (a scrollback and a
selection, no wide characters or alternate screen); folding the two into one is
tracked in go-widgets/toolkit.

## Tests

- 100 % statement coverage, gated in CI (it was 83.4 % in go-slides/slides).
- `FuzzWrite` fuzzes the parser for 45 s on every change; the corpus is
  committed in `testdata/fuzz/FuzzWrite`. It asserts the cursor stays on the
  screen and every run is valid UTF-8.
- `FuzzDamage` asserts every cell a stream changes lies inside its row's
  `DirtySpan`, that `DirtyRows` lists exactly the rows with a span, and that
  `Damage` is Partial only with a dirty row and None only with none, and that
  every wide head has its tail beside it and every tail its head; its corpus
  is committed in `testdata/fuzz/FuzzDamage`. `TestWideModel` checks the
  cells themselves: random prints (insert mode or not), ICH, DCH, ECH and EL on
  rows of 1 to 9 columns must match a naive model cell for cell, a wrong cell
  inside the span included. `TestDamageAllocs` asserts the
  damage cycle allocates nothing. `FuzzViewDamage` and
  `TestViewDamageOnGeneratedStreams` use an oracle independent of the damage
  code: every `ViewCell` that differs after a write (scrolled-back views,
  partial regions, eviction, resizes) must lie inside the reported damage.
- `FuzzText` asserts `Text` over random ranges never panics, is valid UTF-8,
  is symmetric in its arguments and stays within its bound (also with the cap
  lowered); its corpus is committed in `testdata/fuzz/FuzzText`, and
  `FuzzWrite` runs the same check after every stream.
- `TestBombStaysBounded` asserts a scroll bomb is refused within its bounds.
- CI runs on Linux (amd64 and arm64), Windows, 32-bit Linux and
  `GOOS=js GOARCH=wasm`, cross-vets the six 64-bit Linux architectures, and
  runs govulncheck. It has no macOS lane: vt has no darwin-specific code.

## Benchmark against Ghostty

`bench/` is a separate module (so `vt` itself gains no dependency) holding
`vtbench`, which compares vt and Ghostty's own `ghostty-bench +terminal-stream`
on the same bytes, as child processes (`run` by wall clock, `count` by
instructions retired), single core
(`GOMAXPROCS=1` for vt), 120x80, scrollback off on both sides.

```sh
vtbench gen --size 33554432 --out ascii.vt -- ghostty-gen +ascii --line-min=40 --line-max=80
vtbench run --ghostty-bench ghostty-bench --data ascii.vt --rounds 7
```

- Rounds are interleaved (order alternates), an empty-file baseline is
  measured each round, min/median/max are reported, and a series is discarded
  when the 1-minute load average exceeds `--max-load` (default 8), read before
  and after.
- `vtbench stream --dump` prints vt's screen; a test asserts it holds the
  last input lines. `ghostty-bench` cannot dump, so contents are not compared
  against Ghostty.
- Differences: Ghostty's time includes process start and terminal init
  (not measured on its own: the empty-file baseline that `run` subtracts
  carries it) and its page handling, and its scrollback is counted in bytes;
  vt counts lines, tracks damage and selection, and includes Go runtime start.
- Combining marks: `ghostty-bench` runs with `--grapheme-width=legacy` by
  default (mode 2027 off, `src/benchmark/TerminalStream.zig:44`), where
  Ghostty still attaches a zero-width character that follows a printed one
  to the cell before it (`Terminal.zig`, `appendGrapheme`; it ignores one at
  column 0 or after an empty cell, and VS15/VS16 after a non-emoji). vt drops
  them all. `utf8.vt` holds such
  marks (`--grapheme-rate=0.02`), so on that input vt does less work than
  Ghostty, and the utf8 ratio favours vt.
- vt allocates nothing per fed byte once the screen exists:
  `TestWriteStreamAllocs` asserts it on ASCII, multi-byte UTF-8 with a
  combining mark, and SGR input while scrolling, with scrollback off;
  `stream` prints the `mallocs` of a whole run.

### Instruction counts

`vtbench count` runs each program under `/usr/bin/time -l` and reads
"instructions retired", which does not depend on how busy the machine is.
**These are instruction counts, not times, and not a speed**: equal counts can
still take different times (cache misses, SIMD width). **Wall-clock time was
not measured** (see the end of this section).

Counts are in millions, net of each program's own empty-file run, median of 5
runs (min-max spread at most 0.88 % of the median: Ghostty on ascii in the
v0.6.4 run, 667.5 to 673.4; every vt series under 0.58 %), 32 MiB inputs,
120x80, scrollback off,
measured once on one machine (Apple silicon, macOS, Darwin 27.3.0, Go 1.27.5).

| input | vt v0.6.0 | vt v0.6.1 | vt v0.6.2 | vt v0.6.3 | vt v0.6.4 | vt v0.6.5 | ghostty | vt/ghostty, v0.6.0, v0.6.1, v0.6.2, v0.6.3, v0.6.4 then v0.6.5 |
|---|---|---|---|---|---|---|---|---|
| ascii | 18803 | 3998 | 3517 | 1809 | 1819 | 1817 | 596 | 31.5, 6.7, 5.9, 3.0, 3.1, 3.0 |
| utf8 | 14858 | 6943 | 6679 | 5853 | 3504 | 3517 | 1819 | 8.2, 3.8, 3.7, 3.2, 1.9, 1.9 |
| sgr | 8771 | 4153 | 4003 | 3471 | 3487 | 1789 | 1603 | 5.5, 2.6, 2.5, 2.2, 2.2, 1.1 |

The vt v0.6.2 column is the v0.6.2 tag (`5985384`), measured last. The vt
v0.6.1 column was taken on commit `80172f4`, whose source tree is identical to
the v0.6.1 tag (same tree hash `8413b11`); v0.6.1 is v0.6.0 plus the scrollUp
row rotation (go-widgets/vt#13), and v0.6.2 skips rewriting the damage spans
while the damage is already Full (go-widgets/vt#14). The vt v0.6.3 column was
measured on the head of the pull request released as v0.6.3, interleaved with a
fresh run of v0.6.2 that printed 3517, 6679 and 4003 again: scrolling no longer
compares the rows leaving the screen while the damage is Full, moves the row
flags in one block, blanks rows by doubling copies, rotates rows in scrollDown
as scrollUp does, and returns at once from the scrollback when it is off. The
vt v0.6.4 column was measured on the head of the pull request released as
v0.6.4, after a fresh run of v0.6.3 that printed 1809, 5856 and 3474: `Write`
prints a whole well-formed UTF-8 sequence at once instead of decoding it a
byte at a time, and looks the width of a character up in a table generated
from `Width` (and checked against it for every rune by the tests) instead of
searching its ranges; ascii and sgr moved by under 0.6 %. The vt v0.6.5 column
was measured on the head of the pull request released as v0.6.5, after a fresh
run of v0.6.4 that printed 1814, 3497 and 3479 (Ghostty 597, 1818 and 1603 in
the same run): `Write` parses and runs a whole CSI sequence (an optional
private marker, digits, `;` and `:`, the final byte) at once instead of a byte
at a time, falling back to the byte path for anything else; ascii and utf8
moved by under 0.6 % against that fresh run. The ghostty figure is the
one printed by the earlier `count` runs (596 and 598, 1819 and 1818, 1603 and
1604), shown as the first; the v0.6.2 run, with the same `ghostty-bench` binary
and the same inputs, printed 596, 1818 and 1602, within 0.2 % of those; the first figures are kept.

To reproduce:

```sh
# Ghostty 18a6362 (github.com/ghostty-org/ghostty), zig 0.17.1
zig build -Doptimize=ReleaseFast -Demit-bench
# -> zig-out/bin/ghostty-bench and zig-out/bin/ghostty-gen

# the harness, built against the vt version to measure, outside the clone
# (inside it, it would leave an untracked binary); the commands below assume
# vtbench, ghostty-bench and ghostty-gen are on PATH (add zig-out/bin and the
# directory you build into, or call them by full path)
mkdir -p "$HOME/bin" && (cd bench && go build -o "$HOME/bin/vtbench" .)

# generate the inputs (nothing is stored in git; --size is in bytes)
# ghostty-gen +ascii has no --seed option and seeds from the clock
# (src/synthetic/cli.zig:95), so ascii.vt differs on every run; utf8.vt and
# sgr.vt are reproducible with --seed=1.
vtbench gen --size 33554432 --out ascii.vt -- ghostty-gen +ascii --line-min=40 --line-max=80
vtbench gen --size 33554432 --out utf8.vt  -- ghostty-gen +styled --seed=1 --weight-two=0.5 --weight-three=0.5 --weight-four=0.1 --grapheme-rate=0.02
vtbench gen --size 33554432 --out sgr.vt   -- ghostty-gen +styled --seed=1 --style-rate=0.8 --sgr-attrs=3

vtbench count --ghostty-bench ghostty-bench --data ascii.vt --data utf8.vt --data sgr.vt --runs 5
```

`count` takes the empty-file run of each program itself and prints min, median
and max of each side and the net vt/ghostty ratio. To compare two vt versions,
build `vtbench` once per version (the `bench` module requires the vt it is
built with; a `go.work` file placing a checkout of the other version next to
`bench/` does it) and give each build to `count` with `--self`.

The SHA-256 of the three inputs measured above (generated once, used by every
run in the table):

| input | SHA-256 |
|---|---|
| ascii.vt | `98e4dac430ff3e5397058b2f666463ff994ca20d80a647f402076662ca580e2a` |
| utf8.vt | `bf2b8876d4c9ece78f363777e547588a7490d17dc443e341943f865a89fdae01` |
| sgr.vt | `d338ab833061e332a7481051bc589725f817cab1abf62e7997cbc86b9885620e` |

A regenerated `utf8.vt` or `sgr.vt` should match its line; a regenerated
`ascii.vt` will not, and its counts may differ slightly.

- The Ghostty build used a stub for the Metal shader library, because the Metal
  toolchain is missing on the machine: `src/build/SharedDeps.zig` imported an
  empty `stub.metallib` in place of the compiled one. The renderer is not used
  by `terminal-stream`, so the stub does not change what is measured.
- Screen contents: `vtbench stream --dump` printed byte-identical screens
  for v0.6.0 and for the row rotation on all three inputs (and on ascii with
  100 history lines), and for v0.6.1 and v0.6.2 on the same four runs. The
  dump holds characters only, so those comparisons cover characters, not
  colours or attributes. `ghostty-bench` cannot dump its screen, so the contents
  vt and Ghostty end with are **not compared**: equality with Ghostty is
  unverified, and the counts compare work done, not results.
- Allocations: vt makes none per fed byte (`TestWriteStreamAllocs`).
- Bytes copied per scrolled line on 120x80: 151,680 before, none after (only
  row headers are swapped, one blank row is cleared).

Wall-clock ratios: **not measured**. The machine's load stayed far above 8
(other jobs) for the whole session, so every wall-clock series would have
been discarded. Run `vtbench run` on an idle machine to fill this in.

## Licence

BSD 3-Clause, see [LICENSE](LICENSE).
