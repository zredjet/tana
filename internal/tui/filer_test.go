package tui

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"

	"github.com/zredjet/tana/internal/app"
	"github.com/zredjet/tana/internal/fsops"
	"github.com/zredjet/tana/internal/keymap"
	"github.com/zredjet/tana/internal/keys"
	"github.com/zredjet/tana/internal/msg"
	"github.com/zredjet/tana/internal/screen"
)

var update = flag.Bool("update", false, "update the golden files in testdata/filer")

// 見本のフォルダ（filer §5.1 のモック）。パスは Windows の形の文字列のまま使い、どの OS でも同じ画面にする（枠に収まるので切り詰めない）。
const (
	leftDir  = `C:\Users\hiro\Documents`
	rightDir = `D:\backup`
)

var now = time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)

func at(month time.Month, day, hour, minute, sec int) time.Time {
	return time.Date(2026, month, day, hour, minute, sec, 0, time.UTC)
}

func file(name string, size int64, t time.Time) fsops.Entry {
	return fsops.Entry{Name: name, Info: fsops.EntryInfo{Type: fsops.TypeFile, Size: size, ModTime: t}}
}

func typed(name string, typ fsops.EntryType, t time.Time) fsops.Entry {
	return fsops.Entry{Name: name, Info: fsops.EntryInfo{Type: typ, ModTime: t}}
}

// fakeFS は、見本のフォルダの列挙の結果。
func fakeFS() map[string][]fsops.Entry {
	hidden := file("desktop.ini", 282, at(1, 5, 9, 0, 0))
	hidden.Hidden = true
	return map[string][]fsops.Entry{
		leftDir: {
			typed("old-docs", fsops.TypeJunction, time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC)),
			typed("projects", fsops.TypeDir, at(9, 24, 10, 40, 0)),
			typed("写真", fsops.TypeDir, at(9, 12, 9, 15, 0)),
			typed("議事録", fsops.TypeDir, at(9, 20, 18, 2, 0)),
			typed("latest", fsops.TypeSymlink, at(9, 22, 8, 0, 0)),
			file("data.csv", 134217728, at(9, 18, 14, 30, 0)),
			file("README.md", 3174, at(9, 23, 22, 10, 0)),
			file("報告書.docx", 1234567, at(9, 24, 11, 19, 5)),
			file("見積書_2026年度版.xlsx", 49152, at(9, 10, 16, 5, 0)),
			file("bad\x1b[31mname\u202etxt.exe", 10, at(9, 1, 0, 0, 0)),
			file("か\u3099き\u3099.txt", 2048, at(8, 1, 12, 0, 0)),
			file("👨\u200d👩\u200d👧family.jpg", 5<<20, at(8, 2, 12, 0, 0)),
			file("setup.exe", 7<<20, at(7, 7, 7, 7, 0)),
			typed("fifo", fsops.TypeSpecial, at(6, 1, 0, 0, 0)),
			{Name: "unreadable", Err: &fsops.OpError{Op: "lstat", Kind: fsops.KindPermission}},
			hidden,
		},
		rightDir: {
			typed("2025", fsops.TypeDir, time.Date(2025, 12, 28, 10, 0, 0, 0, time.UTC)),
			typed("写真", fsops.TypeDir, at(8, 2, 12, 0, 0)),
			typed("議事録", fsops.TypeDir, at(9, 1, 10, 0, 0)),
			file("archive.zip", 2469606195, at(8, 30, 19, 45, 0)),
			file("報告書.docx", 1153434, at(9, 20, 9, 0, 0)),
		},
	}
}

// scene は、見本の状態の App と、Cmd をその場で動かすもの（app のテストの harness と同じ）。
type scene struct {
	t       *testing.T
	a       *app.App
	f       *Filer
	delayed []app.Cmd
	held    []app.Cmd
	hold    bool
}

func newScene(t *testing.T) *scene {
	t.Helper()
	return newSceneWith(t, nil)
}

// newSceneWith は、設定を mod で変えた newScene。
func newSceneWith(t *testing.T, mod func(*app.Config)) *scene {
	t.Helper()
	fs := fakeFS()
	cfg := app.Config{
		Dirs:           []string{leftDir, rightDir},
		DotFilesHidden: false,
		ReadDir: func(dir string) ([]fsops.Entry, error) {
			if e, ok := fs[dir]; ok {
				return e, nil
			}
			if strings.HasSuffix(dir, "old-docs") {
				return nil, &fsops.OpError{Op: "readdir", Path: dir, Kind: fsops.KindPermission}
			}
			return nil, &fsops.OpError{Op: "readdir", Path: dir, Kind: fsops.KindNotFound}
		},
		Readlink:     func(string) (string, error) { return `D:\backup\latest`, nil },
		ReadHead:     func(string, int) (fsops.Head, error) { return fsops.Head{}, nil },
		Open:         func(string) error { return nil },
		IsExecutable: func(p string, dir bool) bool { return strings.HasSuffix(p, ".exe") },
		CanOpen:      func(string) bool { return true },
		Now:          func() time.Time { return now },
	}
	if mod != nil {
		mod(&cfg)
	}
	a, cmds := app.New(cfg)
	sc := &scene{t: t, a: a, f: &Filer{app: a}}
	sc.run(cmds)
	return sc
}

func (sc *scene) run(cmds []app.Cmd) {
	for _, c := range cmds {
		switch {
		case c.Delay > 0:
			sc.delayed = append(sc.delayed, c)
		case sc.hold:
			sc.held = append(sc.held, c)
		default:
			sc.run(sc.a.Update(c.Run()))
		}
	}
}

// keys は、キーの列を画面のキーの割り当てで app に渡す（Handle と同じ）。
func (sc *scene) keys(evs ...keys.Event) {
	for _, ev := range evs {
		sc.run(sc.f.key(ev))
	}
}

// fire は、Delay のある Cmd（プレビューを読むまでの待ちなど）の待ちが終わったことにする。
func (sc *scene) fire() {
	delayed := sc.delayed
	sc.delayed = nil
	for _, c := range delayed {
		sc.run(sc.a.Update(c.Run()))
	}
}

func key(k keys.Key) keys.Event { return keys.Event{Kind: keys.KeyEvent, Key: k} }
func char(r rune) keys.Event    { return keys.Event{Kind: keys.KeyEvent, Key: keys.KeyRune, Rune: r} }
func ctrl(r rune) keys.Event {
	return keys.Event{Kind: keys.KeyEvent, Key: keys.KeyRune, Rune: r, Mod: keys.ModCtrl}
}
func paste(s string) keys.Event { return keys.Event{Kind: keys.PasteEvent, Text: s} }
func repeat(ev keys.Event, n int) []keys.Event {
	out := make([]keys.Event, n)
	for i := range out {
		out[i] = ev
	}
	return out
}

// moveTo は、操作中のペインのカーソルを名前 name の項目に、Home と ↓ で動かす。
func (sc *scene) moveTo(name string) {
	sc.t.Helper()
	p := sc.a.Panes()[sc.a.Active()]
	for i := range p.Len() {
		if p.Item(i).Name == name {
			sc.keys(key(keys.KeyHome))
			sc.keys(repeat(key(keys.KeyDown), i)...)
			return
		}
	}
	sc.t.Fatalf("%q not in the pane", name)
}

// mainState は、モックの状態にする: 写真・議事録・報告書.docx をマークし、カーソルを報告書.docx に置く。
func (sc *scene) mainState() {
	sc.moveTo("写真")
	sc.keys(char(' '), char(' ')) // 写真・議事録
	sc.moveTo("報告書.docx")
	sc.keys(char(' '), key(keys.KeyUp))
}

// draw は、cols×rows の画面に描く（Loop と同じく、空白に戻してから描く）。
func (sc *scene) draw(cols, rows int) *screen.Screen {
	s := screen.New(cols, rows)
	sc.f.Draw(s)
	return s
}

var colorNames = []string{"default", "black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
	"brightblack", "brightred", "brightgreen", "brightyellow", "brightblue", "brightmagenta", "brightcyan", "brightwhite"}

func styleString(st screen.Style) string {
	var attrs []string
	for _, a := range []struct {
		a    screen.Attr
		name string
	}{{screen.AttrBold, "bold"}, {screen.AttrDim, "dim"}, {screen.AttrUnderline, "underline"}, {screen.AttrReverse, "reverse"}} {
		if st.Attr&a.a != 0 {
			attrs = append(attrs, a.name)
		}
	}
	return fmt.Sprintf("fg=%s bg=%s %s", colorNames[st.FG], colorNames[st.BG], strings.Join(attrs, ","))
}

// render は、格子を文字列にする。各行の文字（行末に | を付ける）、セルごとの見た目の記号と凡例、本物のカーソル。
func render(s *screen.Screen) string {
	cols, rows := s.Size()
	var b strings.Builder
	for y := range rows {
		b.WriteString(s.Row(y))
		b.WriteString("|\n")
	}
	b.WriteString("-- styles --\n")
	legend := map[screen.Style]byte{{}: '.'}
	var order []screen.Style
	next := byte('a')
	for y := range rows {
		for x := range cols {
			st := s.Cell(x, y).Style
			l, ok := legend[st]
			if !ok {
				l, next = next, next+1
				legend[st] = l
				order = append(order, st)
			}
			b.WriteByte(l)
		}
		b.WriteByte('\n')
	}
	for _, st := range order {
		fmt.Fprintf(&b, "%c = %s\n", legend[st], strings.TrimSpace(styleString(st)))
	}
	x, y, visible := s.Cursor()
	fmt.Fprintf(&b, "-- cursor --\n%d %d %v\n", x, y, visible)
	return b.String()
}

// golden は、描いた画面をゴールデンファイルと比べる（filer §10）。-update で書き直す。
func golden(t *testing.T, name string, s *screen.Screen) {
	t.Helper()
	got := render(s)
	path := filepath.Join("testdata", "filer", name+".golden")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/tui -run TestGolden -update to create it)", err)
	}
	if got == string(want) {
		return
	}
	gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	for i := range max(len(gl), len(wl)) {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			t.Errorf("%s differs at line %d:\n got: %s\nwant: %s", path, i+1, g, w)
			return
		}
	}
}

// TestGoldenFilesLF は、ゴールデンファイルの改行が LF のままであることを確認する。
// Windows のチェックアウト（core.autocrlf）で CRLF に変わると、すべての比較が 1 行目で食い違う（.gitattributes で防ぐ）。
func TestGoldenFilesLF(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("testdata", "filer", "*.golden"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden files: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "\r") {
			t.Errorf("%s has CR (checked out with CRLF; see .gitattributes)", f)
		}
	}
}

// TestGoldenMain は、メイン画面を 80×24 と 120×40 で描く（filer §5.1 のモックが出発点）。
func TestGoldenMain(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	sc.mainState()
	golden(t, "main-80x24", sc.draw(80, 24))
	golden(t, "main-120x40", sc.draw(120, 40))
	// 隠しファイルを出して、右のペインに移る（更新日時を隠す幅は TestColumns で確認する）。
	sc.keys(char('.'))
	sc.keys(key(keys.KeyTab))
	golden(t, "main-hidden-right-80x24", sc.draw(80, 24))
}

// TestGoldenStatus は、状態行（リンク先、置き換えた名前、エラー）を描く。
func TestGoldenStatus(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	sc.moveTo("latest") // リンク。リンク先を読む
	golden(t, "status-link-80x24", sc.draw(80, 24))
	sc.moveTo("bad\x1b[31mname\u202etxt.exe")
	golden(t, "status-replaced-80x24", sc.draw(80, 24))
	sc.moveTo("unreadable") // 調べられなかった項目
	golden(t, "status-error-80x24", sc.draw(80, 24))
}

// TestGoldenDialogs は、パスの入力・実行の確認・ヘルプを描く。
func TestGoldenDialogs(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	sc.keys(char('g'), key(keys.KeyBackspace))
	sc.keys(paste(`\新しい場所` + "\nignored"))
	golden(t, "path-80x24", sc.draw(80, 24))
	sc.keys(key(keys.KeyEsc))

	sc.moveTo("setup.exe")
	sc.keys(key(keys.KeyEnter))
	if top(sc.a) != app.RoleExec {
		t.Fatalf("top %v, want the exec confirmation", top(sc.a))
	}
	golden(t, "exec-80x24", sc.draw(80, 24))
	sc.keys(char('n'))

	sc.keys(char('?'))
	golden(t, "help-80x24", sc.draw(80, 24))
	golden(t, "help-120x40", sc.draw(120, 40))
}

// TestGoldenLoadingAndErrors は、読み込み中の表示と、フォルダに入れなかったときのメッセージを描く（filer §6）。
func TestGoldenLoadingAndErrors(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	sc.moveTo("old-docs") // 開けない
	sc.keys(key(keys.KeyEnter))
	golden(t, "error-80x24", sc.draw(80, 24))
	sc.moveTo("projects")
	sc.hold = true
	sc.keys(key(keys.KeyEnter))
	sc.run(sc.a.Update(sc.delayed[len(sc.delayed)-1].Run())) // 0.2 秒が過ぎた
	golden(t, "loading-80x24", sc.draw(80, 24))
	sc.keys(key(keys.KeyEsc))
	if text, _ := sc.a.Message(); text != msg.LoadCanceled {
		t.Errorf("message after Esc = %q", text)
	}
}

// TestGoldenTooSmall は、80×24 より小さい端末では「端末が小さすぎます」だけを出すことを確認する（filer §3）。
func TestGoldenTooSmall(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	golden(t, "small-79x24", sc.draw(79, 24))
	s := sc.draw(80, 23)
	if got := strings.TrimSpace(s.Row(0)); got != msg.TooSmall {
		t.Errorf("80x23: %q", got)
	}
}

// TestKeyMap は、キーの割り当てと、貼り付けをコマンドとして解釈しないことを確認する（filer §7、tui §5）。
func TestKeyMap(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	for _, tt := range []struct {
		ev   keys.Event
		want app.ActionKind
	}{
		{key(keys.KeyUp), app.ActUp}, {char('k'), app.ActUp}, {key(keys.KeyDown), app.ActDown}, {char('j'), app.ActDown},
		{key(keys.KeyPageUp), app.ActPageUp}, {key(keys.KeyPageDown), app.ActPageDown},
		{key(keys.KeyHome), app.ActHome}, {key(keys.KeyEnd), app.ActEnd},
		{key(keys.KeyEnter), app.ActEnter}, {key(keys.KeyBackspace), app.ActParent}, {key(keys.KeyTab), app.ActNextPane},
		{key(keys.KeyLeft), app.ActParent}, {key(keys.KeyRight), app.ActEnterDir},
		{char(' '), app.ActMark}, {char('a'), app.ActMarkAll}, {char('.'), app.ActToggleHidden}, {ctrl('r'), app.ActReload},
		{char('g'), app.ActGoPath}, {char('='), app.ActSyncOther}, {char('?'), app.ActHelp}, {char('q'), app.ActQuit},
		{key(keys.KeyEsc), app.ActCancel}, {char('d'), app.ActTrash}, {char('D'), app.ActPurge},
		{char('r'), app.ActRename}, {char('n'), app.ActNewDir},
		{char('y'), app.ActYank}, {char('p'), app.ActPasteCopy}, {char('P'), app.ActPasteMove}, {char('L'), app.ActLastResult},
		{char('h'), app.ActParent}, {char('l'), app.ActEnterDir},
	} {
		if act, ok := sc.action(tt.ev); !ok || act.Kind != tt.want {
			t.Errorf("%v: %v %v, want %v", tt.ev, act.Kind, ok, tt.want)
		}
	}
	for _, ev := range []keys.Event{paste("q"), paste("D"), paste("\r"), ctrl('c'), char('x'), char('c'), char('m'), {Kind: keys.UnknownEvent, Raw: "\x1b[?1c"}} {
		if act, ok := sc.action(ev); ok {
			t.Errorf("%v: %v, want no action", ev, act)
		}
	}
}

// TestPastePath は、パスの入力欄への貼り付けは最初の行だけを入れることを確認する。改行は LF・CRLF・CR のどれでも届く。
func TestPastePath(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	sc.keys(char('g'))
	for _, tt := range []struct{ text, want string }{
		{"C:\\x\nnext", "C:\\x"}, {"/a b\r\nnext", "/a b"}, {"/tmp\rnext", "/tmp"}, {"one", "one"}, {"\rnext", ""},
	} {
		act, ok := sc.action(paste(tt.text))
		if !ok || act.Kind != app.ActInsert || act.Text != tt.want {
			t.Errorf("paste %q: %v %q %v, want insert %q", tt.text, act.Kind, act.Text, ok, tt.want)
		}
	}
}

// TestColumns は、ペインの内側の幅による欄の割り当てを確認する。狭ければ更新日時を隠して名前に回す（filer §5.1）。
func TestColumns(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		w, nameW int
		date     bool
	}{
		{38, 19, true},  // 80 桁の 2 ペイン
		{58, 39, true},  // 120 桁の 2 ペイン
		{35, 16, true},  // 名前の欄が minNameW ちょうど
		{34, 27, false}, // 名前の欄が minNameW より狭くなるので、更新日時を隠す
		{8, 1, false},
		{1, 1, false},
	} {
		nameW, date := columns(tt.w)
		if nameW != tt.nameW || date != tt.date {
			t.Errorf("columns(%d) = %d, %v, want %d, %v", tt.w, nameW, date, tt.nameW, tt.date)
		}
		if used := 1 + nameW + 1 + sizeW; date && used+1+dateW > tt.w || !date && tt.w >= 7 && used > tt.w {
			t.Errorf("columns(%d): %d columns do not fit", tt.w, used)
		}
	}
}

// TestRunFiler は、端末（偽物）の上でファイラーを動かし、本物の fsops で一覧を描いて、q で終わることを確認する。
func TestRunFiler(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newFakeTerm(80, 24)
	sent := false
	f.onWrite = func(out string) {
		if !sent && strings.Contains(out, "hello.txt") { // 一覧を描いたら終える
			sent = true
			f.send("q")
		}
	}
	cfg := app.DefaultConfig([]string{dir, dir})
	cfg.Open = func(p string) error { t.Errorf("opened %s", p); return nil } // アプリを起動しない
	a, cmds := app.New(cfg)
	if err := RunFiler(New(f), a, cmds); err != nil {
		t.Fatalf("RunFiler: %v", err)
	}
	if !sent || f.restoreCount() != 1 {
		t.Errorf("listing drawn %v, restored %d times", sent, f.restoreCount())
	}
}

// BenchmarkDraw100k は、10 万件のフォルダで、カーソルを 1 行動かして描き、差分を書く時間を計測する（filer VU8、VU1 の「スクロールが遅れない」）。
func BenchmarkDraw100k(b *testing.B) {
	entries := make([]fsops.Entry, 100_000)
	for i := range entries {
		entries[i] = file(fmt.Sprintf("報告書_%06d.docx", i), int64(i)*1000, at(9, 1+i%28, i%24, i%60, 0))
	}
	cfg := app.Config{
		Dirs:    []string{leftDir, rightDir},
		ReadDir: func(string) ([]fsops.Entry, error) { return entries, nil },
		Now:     func() time.Time { return now },
	}
	a, cmds := app.New(cfg)
	for _, c := range cmds {
		if c.Delay == 0 {
			a.Update(c.Run())
		}
	}
	f := &Filer{app: a}
	s := screen.New(120, 40)
	for b.Loop() {
		a.Do(app.Action{Kind: app.ActDown})
		s.Fill(screen.Region{W: 120, H: 40}, screen.Style{})
		f.Draw(s)
		if err := s.Flush(io.Discard); err != nil {
			b.Fatal(err)
		}
	}
}

// Yazi 風の表示の見本（filer §5.3）。パスは / で書き、どの OS でも同じ画面にする（親のパスは画面に出さない）。
const (
	colDir  = "/Users/hiro/Documents"
	colHome = "/Users/hiro" // colDir の親。filepath.Dir は Windows で \ にするので、見出しに出すパスは文字列で書く
)

func columnsFS(t *testing.T) (map[string][]fsops.Entry, map[string][]byte) {
	home := filepath.Dir(colDir)
	hidden := typed("AppData", fsops.TypeDir, at(6, 21, 18, 44, 0))
	hidden.Hidden = true
	memo := "買い物\tメモ\n- 牛乳\n- パン\n\x1b[31m赤い文字\x1b[0m\n" + "とても長い行" + strings.Repeat("あ", 40) + "\n"
	old, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte("古い文字コード（Shift_JIS）\r\n２行目\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[string][]fsops.Entry{
		filepath.Dir(home): {typed("hiro", fsops.TypeDir, at(9, 1, 0, 0, 0)), typed("Shared", fsops.TypeDir, at(1, 1, 0, 0, 0))},
		home: {hidden, typed("Desktop", fsops.TypeDir, at(9, 20, 10, 0, 0)), typed("Documents", fsops.TypeDir, at(9, 24, 11, 19, 0)),
			typed("Downloads", fsops.TypeDir, at(9, 25, 9, 0, 0)), typed("Music", fsops.TypeDir, at(8, 1, 0, 0, 0)),
			file(".zshrc", 120, at(9, 1, 0, 0, 0))},
		filepath.Clean(colDir): {typed("写真", fsops.TypeDir, at(9, 12, 9, 15, 0)), typed("議事録", fsops.TypeDir, at(9, 20, 18, 2, 0)),
			typed("空のフォルダ", fsops.TypeDir, at(9, 1, 0, 0, 0)), file("メモ.txt", int64(len(memo)), at(9, 26, 10, 0, 0)),
			file("古いメモ.txt", int64(len(old)), at(2, 3, 4, 5, 0)), file("data.bin", 8, at(9, 2, 0, 0, 0)), file(".hidden", 1, at(9, 2, 0, 0, 0))},
		filepath.Join(colDir, "写真"): {typed("2025年度", fsops.TypeDir, at(1, 1, 0, 0, 0)), typed("2026年度", fsops.TypeDir, at(1, 1, 0, 0, 0)),
			file("議事録.docx", 1000, at(1, 1, 0, 0, 0)), file("予算.xlsx", 2000, at(1, 1, 0, 0, 0))},
		filepath.Join(colDir, "空のフォルダ"): {},
		filepath.Join(home, "AppData"):  {typed("Local", fsops.TypeDir, at(1, 1, 0, 0, 0))},
	}
	files := map[string][]byte{
		filepath.Join(colDir, "メモ.txt"):   []byte(memo),
		filepath.Join(colDir, "古いメモ.txt"): old,
		filepath.Join(colDir, "data.bin"): []byte("\x00\x01binary"),
	}
	return dirs, files
}

// newColumnsScene は、Yazi 風の表示にした場面を作る。左のペインは colDir、右のペインはその親。
func newColumnsScene(t *testing.T) *scene {
	t.Helper()
	return newColumnsSceneWith(t, nil)
}

// newColumnsSceneWith は、設定を mod で変えた newColumnsScene。
func newColumnsSceneWith(t *testing.T, mod func(*app.Config)) *scene {
	t.Helper()
	dirs, files := columnsFS(t)
	cfg := app.Config{
		Dirs:           []string{colDir, colHome},
		DotFilesHidden: true,
		// Windows では、移動した後のパスは \ で区切られるので、見本は Clean した形で引く。
		ReadDir: func(dir string) ([]fsops.Entry, error) {
			if e, ok := dirs[filepath.Clean(dir)]; ok {
				return e, nil
			}
			return nil, &fsops.OpError{Op: "readdir", Path: dir, Kind: fsops.KindNotFound}
		},
		ReadHead: func(p string, max int) (fsops.Head, error) {
			b, ok := files[filepath.Clean(p)]
			if !ok {
				return fsops.Head{}, &fsops.OpError{Op: "readhead", Path: p, Kind: fsops.KindNotFound}
			}
			return fsops.Head{Data: b[:min(len(b), max)], Size: int64(len(b))}, nil
		},
		Readlink:     func(string) (string, error) { return "", nil },
		Open:         func(string) error { return nil },
		IsExecutable: func(string, bool) bool { return false },
		CanOpen:      func(string) bool { return true },
		Now:          func() time.Time { return now },
	}
	if mod != nil {
		mod(&cfg)
	}
	a, cmds := app.New(cfg)
	sc := &scene{t: t, a: a, f: &Filer{app: a}}
	sc.run(cmds)
	sc.keys(char('v'))
	return sc
}

// TestGoldenColumns は、Yazi 風の表示（親フォルダ・操作中のペイン・プレビュー）を描く（filer §5.3・§6）。
func TestGoldenColumns(t *testing.T) {
	t.Parallel()
	sc := newColumnsScene(t)
	sc.moveTo("写真")
	if pv := sc.a.Preview(); pv.Kind != app.PreviewNone {
		t.Errorf("preview %v before the cursor rested", pv.Kind)
	}
	sc.fire()
	golden(t, "columns-dir-80x24", sc.draw(80, 24))
	sc.moveTo("メモ.txt")
	sc.fire()
	golden(t, "columns-text-80x24", sc.draw(80, 24))
	golden(t, "columns-text-120x40", sc.draw(120, 40))
	sc.moveTo("古いメモ.txt")
	sc.fire()
	golden(t, "columns-sjis-80x24", sc.draw(80, 24))
	sc.moveTo("data.bin")
	sc.fire()
	golden(t, "columns-binary-80x24", sc.draw(80, 24))
	sc.moveTo("空のフォルダ")
	sc.fire()
	sc.keys(char('.')) // 隠しファイルも出す（親フォルダの列の AppData・.zshrc）
	golden(t, "columns-empty-hidden-80x24", sc.draw(80, 24))
	sc.keys(char('.'), key(keys.KeyTab)) // もう一方のペイン（[2/2]）
	sc.fire()
	golden(t, "columns-tab-80x24", sc.draw(80, 24))
}

// TestColumnsKeys は、Yazi 風の表示の ← → と、v で戻したときに 2 ペインの画面が元どおりであることを確認する。
func TestColumnsKeys(t *testing.T) {
	t.Parallel()
	sc := newColumnsScene(t)
	if act, _ := sc.action(key(keys.KeyLeft)); act.Kind != app.ActParent {
		t.Errorf("Left in columns: %v, want ActParent", act.Kind)
	}
	if act, _ := sc.action(key(keys.KeyRight)); act.Kind != app.ActEnterDir {
		t.Errorf("Right in columns: %v, want ActEnterDir", act.Kind)
	}
	sc.moveTo("写真")
	sc.keys(key(keys.KeyRight))
	if got := sc.a.Panes()[0].Dir(); got != filepath.Join(colDir, "写真") {
		t.Errorf("Right: Dir %q", got)
	}
	sc.keys(key(keys.KeyLeft))
	if got := sc.a.Panes()[0].Dir(); got != filepath.Clean(colDir) {
		t.Errorf("Left: Dir %q", got)
	}
	sc.keys(char('v'))
	panes := render(sc.draw(80, 24))
	sc.keys(char('v'), char('v'))
	if again := render(sc.draw(80, 24)); again != panes {
		t.Error("switching the view twice changed the two-pane screen")
	}
	if act, _ := sc.action(key(keys.KeyLeft)); act.Kind != app.ActParent {
		t.Errorf("Left in panes: %v, want ActParent (the same as in columns)", act.Kind)
	}
	sc.keys(char('g'), char('v')) // 入力欄では v は文字
	if got := modal[app.PathView](sc.a).Edit.Text(); !strings.HasSuffix(got, "v") || sc.f.view != viewPanes {
		t.Errorf("v in the path input: %q, view %v", got, sc.f.view)
	}
}

// TestRedrawKey は、Ctrl+L で、次に描くときに画面全体を端末に書き直すことを確認する（入力欄を開いていても）。
func TestRedrawKey(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	s := screen.New(80, 24)
	flush := func() string {
		var b strings.Builder
		s.Fill(screen.Region{W: 80, H: 24}, screen.Style{})
		sc.f.Draw(s)
		if err := s.Flush(&b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	flush()
	if out := flush(); out != "" {
		t.Fatalf("second flush without changes wrote %q", out)
	}
	sc.keys(char('g'), ctrl('l'))
	if top(sc.a) != app.RolePath {
		t.Fatal("Ctrl+L closed the path input")
	}
	flush()
	sc.keys(ctrl('l'))
	if out := flush(); !strings.Contains(out, "C:\\Users\\hiro\\Documents") || !strings.Contains(out, "報告書.docx") {
		t.Errorf("Ctrl+L did not rewrite the whole screen: %q", out)
	}
	if out := flush(); out != "" {
		t.Errorf("the flush after the redraw wrote %q", out)
	}
}

// TestColumnsHiddenCurrent は、隠しフォルダの中にいるとき、隠しファイルを表示しなくても、親フォルダの列にそのフォルダを反転して出すことを確認する。
func TestColumnsHiddenCurrent(t *testing.T) {
	t.Parallel()
	sc := newColumnsScene(t)
	sc.keys(key(keys.KeyLeft)) // colHome へ
	sc.keys(char('.'))         // 隠しファイルを出して AppData に入る
	sc.moveTo("AppData")
	sc.keys(key(keys.KeyRight), char('.'))
	s := sc.draw(80, 24)
	for y := range 24 {
		if strings.HasPrefix(s.Row(y)[len("│ "):], "AppData") {
			if st := s.Cell(2, y).Style; st.Attr&screen.AttrReverse == 0 {
				t.Errorf("AppData in the parent column is not highlighted: %+v", st)
			}
			return
		}
	}
	t.Errorf("the hidden current folder is not in the parent column:\n%s", render(s))
}

// TestMessageClearedByAnyKey は、割り当てのないキー・v・Ctrl+L・貼り付けでも、メッセージ行を消すことを確認する（filer §5.1「次のキー入力で消す」）。
// TestPlanningKeys は、計画を作っている間のキーを確認する。v は表示形式を切り替える。
// メッセージ行は、「計画を作成中」を出している間だけ消さない（filer §5.1）。
func TestPlanningKeys(t *testing.T) {
	t.Parallel()
	sc, _ := newOpScene(t, fsops.OpCopy, nil, nil)
	sc.keys(key(keys.KeyEsc), key(keys.KeyTab)) // 確認をやめ、左のペインへ
	sc.moveTo("メモ.txt")
	sc.hold = true
	sc.keys(key(keys.KeyEnter)) // 開く前の確認
	held := sc.held
	sc.held = nil
	for _, c := range held {
		sc.run(sc.a.Update(c.Run())) // 開く処理が held に入る
	}
	if len(sc.held) != 1 {
		t.Fatalf("held %d, want the open command", len(sc.held))
	}
	open := sc.held[0]
	sc.held = nil
	sc.keys(key(keys.KeyTab), char('p')) // 計画を作り始める（計画の処理は held に残る）
	if top(sc.a) != app.RolePlanning || modal[app.PlanningView](sc.a).Slow || len(sc.held) != 1 {
		t.Fatalf("top %v slow %v held %d, want planning (not slow yet)", top(sc.a), modal[app.PlanningView](sc.a).Slow, len(sc.held))
	}
	view := sc.f.view
	sc.run(sc.a.Update(open.Run())) // 計画を作っている間に届いた結果
	sc.keys(char('x'))
	if text, _ := sc.a.Message(); text != "" {
		t.Errorf("before the planning notice: message %q remains", text)
	}
	sc.keys(char('v'))
	if sc.f.view == view {
		t.Error("v did not switch the view while planning")
	}
	sc.fire() // 0.2 秒が過ぎた（「計画を作成中」を出す）
	if !modal[app.PlanningView](sc.a).Slow {
		t.Fatal("the planning notice is not shown")
	}
	sc.run(sc.a.Update(open.Run()))
	want, _ := sc.a.Message()
	sc.keys(char('x'), char('v'))
	if text, _ := sc.a.Message(); text != want || want == "" {
		t.Errorf("during the planning notice: message %q, want %q kept", text, want)
	}
	if sc.f.view != view {
		t.Error("v did not switch the view back while the planning notice is shown")
	}
}

func TestMessageClearedByAnyKey(t *testing.T) {
	t.Parallel()
	sc := newScene(t)
	for _, ev := range []keys.Event{char('x'), char('v'), ctrl('l'), paste("q")} {
		sc.keys(char('p')) // 記憶していないので、メッセージ行に「記憶した項目がありません」
		if text, _ := sc.a.Message(); text != msg.NothingYanked {
			t.Fatalf("message %q", text)
		}
		sc.keys(ev)
		if text, _ := sc.a.Message(); text != "" {
			t.Errorf("%v: message %q remains", ev, text)
		}
	}
}

// top は、一番上の重ねる部品の役割（なければ RoleNone）。
func top(a *app.App) app.Role {
	if m := a.Modals(); len(m) > 0 {
		return m[len(m)-1].Role()
	}
	return app.RoleNone
}

// modal は、重ねた部品のうち、内容の型が T の一番上のもの（なければ零値）。
func modal[T app.View](a *app.App) T {
	v, _ := app.ModalView[T](a)
	return v
}

// action は、キー入力を app の操作に変える（tui の中だけの操作は false）。
func (sc *scene) action(ev keys.Event) (app.Action, bool) {
	act, loc, ok := sc.f.resolve(ev)
	return act, ok && loc == keymap.LocalNone
}
