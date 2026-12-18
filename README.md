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
  Combining marks are dropped (a cell holds one code point).
- **Cheap to draw:** `TakeDirty` lists the rows changed since the last call, and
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
  `Term.EncodePaste` replaces the bytes xterm and ghostty refuse (NUL, BS, ENQ,
  EOT, ESC, DEL, ^C ^U ^Z...) by a space, then wraps bracketed paste or maps LF
  to CR. Keypad-key and mouse-event encoders are not there yet.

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
- `TestBombStaysBounded` asserts a scroll bomb is refused within its bounds.
- CI runs on Linux (amd64 and arm64), macOS, Windows, 32-bit Linux and
  `GOOS=js GOARCH=wasm`, cross-vets the six 64-bit Linux architectures, and
  runs govulncheck.

## Licence

BSD 3-Clause, see [LICENSE](LICENSE).
