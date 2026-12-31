# 端末の実測の結果

`cmd/tuiprobe` で計測した結果（docs/SPEC-filer.md §12.1、docs/SPEC-tui.md §9）。ファイルは `<端末>-<日付>.json`。
各ファイルは、計測した回ごとの節を持つ。

| 節 | 内容 |
|---|---|
| `width` | 文字列ごとに、端末が進めた桁数（`advance`）。カーソル位置の問い合わせ（`ESC[6n`）で得た値で、目で見た判断ではない。問い合わせの応答（`queries`）も持つ |
| `width_utf8cp`・`width_writefile` | Windows の出力の方法を変えて計測したもの（VT1）。既定の `width` は `WriteConsoleW` |
| `width_novtinput` | Windows で VT の入力モードを付けずに測ろうとしたもの。カーソル位置の報告が届かず、3 件で止まった（VT2） |
| `keys` | 案内に従って押したキーの記録。Unix はバイト列と読み取りの時刻、Windows は入力のレコード（VT の入力モードなし） |
| `keys_vtinput` | Windows で VT の入力モード（`ENABLE_VIRTUAL_TERMINAL_INPUT`）を付けた記録（VT2） |
| `modes` | フェーズ16。制御シーケンスが文字として表示されないか（`set_reset`）、自動改行を切れるか（`autowrap`）、DECRQM の応答（`queries`。Terminal.app では送らない）（VT5）。結合しうる 2 つの書記素クラスタを、位置を再指定して・続けて・右から書いたときに端末が進めた桁（`joins`。VT7） |
| `screen` | フェーズ16。確認用の画面を開発者が操作した記録の配列（起動するたびに後ろに加える）。キー（`keys`）、入力欄で確定・取り消した文字列（`inputs`）、大きさの変更のイベントと 250 ミリ秒ごとの見回りで見つけた変化（`resizes`。VT4）、フレームの時間、終わり方（`exit`）（VU1・VU4） |
| `screen_selftest_*` | フェーズ16。キーを押さずに終わり方を試した記録（`panic`・`worker_panic`・`signal`。signal は Unix だけ）。端末が戻ったことは撮影で確認した（T1） |

`keys` の各手順の `hex` は、届いたものをつないだもの（Windows は、キーを押したレコードの文字を UTF-8 にしたもの）。
`reads` が読み取りごとの生の記録で、`t_ms` はその手順の最初のキーの入力からの時間。
`recorded_at` が違う手順は、`-steps` で撮り直したもの。

## 環境（2026-09-26）

| 端末 | バージョン | OS | フォントなど | 計測した人 |
|---|---|---|---|---|
| Terminal.app | 2.15（TERM_PROGRAM_VERSION 470.2） | macOS 26.5.1（25F80） | SF Mono Terminal 12pt（プロファイル Clear Dark）、120×30 | width: Claude、keys: 開発者 |
| iTerm2 | 3.7.2 | macOS 26.5.1（25F80） | BIZ UDGothic 15pt、幅が曖昧な文字を 2 桁にする設定はオフ、Option は Normal、80×25 | width: Claude、keys: 開発者 |
| Windows Terminal | 1.24.11911.0 | Windows 11（ARM 版、Parallels）10.0.26200 | Cascadia Mono 12pt（既定）、日本語のキーボード配列（00000411）、コードページ 932 | width: Claude、keys: 開発者 |
| conhost | 10.0.26100.8875 | 同上 | 既定のフォント。`conhost.exe` から直接起動 | width: Claude、keys: 開発者 |

キーボード: Mac の実物のキーボード。Windows は、Mac のキーボードから Parallels を通して入力した。

## 計測方法

- width: Mac は `open -a` で起動した（`tuiprobe width -hold 45s` など）。Windows は `prlctl exec` で `wt.exe` と `conhost.exe` を起動した。
- keys: 開発者が案内に従って押した。Windows は `C:\Users\redjet\tana-probe` の起動用のファイル（`w-keys.cmd`・`c-keys.cmd`）から起動した。
  貼り付ける文字列（`paste_text`）は、Mac は `pbcopy`、Windows は起動用のファイルが `Set-Clipboard` でクリップボードに入れた。

## 注意

- F11 は、どの端末でも届かなかった（`no_input`）。macOS が F11 を取る（デスクトップを表示）。Windows Terminal も F11 を全画面の切り替えに使う。
- Claude が computer use で送るキーは、Windows の VM では当てにならなかった。
  Esc は computer use の停止のキーなので届かない。文字のキーは Windows 11 の長押しの候補（Å など）を開き、後のキーを飲み込んだ。
  そのため、keys はすべて開発者が実物のキーボードで記録した。
- conhost では、このプローブの入力モード（`ENABLE_PROCESSED_INPUT` と `ENABLE_LINE_INPUT` を外す）で Ctrl＋V が貼り付けにならず、キー（`^V`）として届く。
  conhost の貼り付けは、ウィンドウの右クリックのメニューから撮り直した（`recorded_at` が 11:06 以降のもの）。
- conhost は、貼り付けた BMP の外の文字（🍣）を、Alt＋テンキーの並びで届け、文字（サロゲートの半分）を Alt を離したレコードに載せる。
  conhost の貼り付けの手順の `hex` はキーを押したレコードの文字だけから作ったので、🍣 が欠けている（レコードの `reads` には残っている）。
  プローブは、この後で Alt を離したレコードの文字も含めるように修正した。
- VM では、Mac の option＋A が Ctrl＋A として届くことがあった（Parallels のキーの対応によると思われる）。
  conhost（VT の入力モードあり）の `alt-a` は、撮り直しても Ctrl＋A だったので、未確認とする。
- Windows の VM は ARM 版の Windows 11 で、日本語の環境（コードページ 932）。x64 の PC や Windows 10 の conhost とは違いうる。
- 描画のずれの広がり（filer §12.1）は、`width` の最後の画面を Claude が撮影して確認した（画像はリポジトリに置いていない）。見えたことは filer §12.5 に書いた。

## フェーズ16（2026-09-26）

- `modes`・`screen_selftest_*` は Claude が起動した（Mac は `open -a`、Windows は `prlctl exec` で `wt.exe`・`conhost.exe`）。画面は Mac は computer use、Windows は `prlctl capture` で撮影した。
  Windows Terminal のバージョンは 1.24.11911.0 のまま（`Get-AppxPackage` で確認した）。
- `screen` は開発者が操作した（Mac は `.vmstage/mac-screen-*.sh`、Windows は `8-wt-screen.cmd`・`9-conhost-screen.cmd`）。
  最初の回は、再起動したときに記録が上書きされた（プローブの不具合。修正して配列にした）。残っている最初の要素は、ウィンドウを閉じて終わった短い回
  （Terminal.app は SIGHUP、Windows はコンソールを閉じる通知が SIGTERM として届いた）で、2 つめの要素が入力欄と大きさの変更を試した回。
  キーの区別（Shift＋英字は大文字、Ctrl＋M は Enter、Ctrl＋I は Tab、conhost の Ctrl＋V は貼り付けにならずキー）と、IME の変換中の見え方は、開発者の報告による。
- `modes` の `joins` の「右から書く」行は、a の場所を空白にしてから b を書き、その後で a を書いたもの。分かれて描かれたかは撮影で確認した（結果は tui §9 の VT7）。


## フェーズ18（2026-09-26）

- VU7・VU8・VU10 の記録は `phase18-2026-09-26.md`。どれも、環境変数を設定したときだけ動くテスト（`TANA_VU7_PATHS`・`TANA_VU8`・`TANA_VU10`）の出力。
- VU10 は、VM の中で実際に `.cmd` を起動する（コンソールのウィンドウが一瞬開く）。`%USERPROFILE%\tana-probe\tmp` の中のファイルだけを作って開いた。

## フェーズ20（2026-09-27）

- VU5 の記録は `phase20-2026-09-27.md`。事前確認を飛ばす fsops のテスト（`TestTrashPreDeleteAbortHelper`。`FSOPS_TRASH_HELPER_PATH`）を、VM の端末の中で動かし、画面を撮った。
- 試験用のボリューム（`%USERPROFILE%\tana-probe\vu5.vhdx` を `R:` につないだもの）と、そのごみ箱の最大サイズの設定は、開発者が行った。ファイルは `R:\tana-vu5` の中だけに作った。

## フェーズ21（2026-09-27）

- 手動の確認の記録は `phase21-2026-09-27.md`。手順は `docs/manual-check.md`。VU5 の続きは、端末でキーを押すのを待ってから、事前確認を飛ばす fsops のテストを動かした。
- VM の画面は `prlctl capture` で 2 秒ごとに撮り、確認した後に捨てた（リポジトリには入れない）。
