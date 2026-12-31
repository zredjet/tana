package fsops

import "golang.org/x/sys/unix"

// readOnlySys は、p が macOS のロック（UF_IMMUTABLE）付きかを返す関数を返す。
// §17 の分類（EPERM を ReadOnly と Permission に分ける）に使う。
func readOnlySys(p string) func() bool {
	return func() bool {
		var st unix.Stat_t
		return ignoringEINTR(func() error { return unix.Lstat(p, &st) }) == nil && st.Flags&unix.UF_IMMUTABLE != 0
	}
}

// dirLockedSys は、フォルダ p がロック（UF_IMMUTABLE）されているかを返す関数を返す（Mkdir の EPERM の分類。§11.4）。
// Mkdir は途中の要素のリンクを辿るので、p がリンクならリンク先を調べる。
func dirLockedSys(p string) func() bool {
	return func() bool {
		var st unix.Stat_t
		return ignoringEINTR(func() error { return unix.Stat(p, &st) }) == nil && st.Flags&unix.UF_IMMUTABLE != 0
	}
}

// statHidden は、UF_HIDDEN（Finder で隠すフラグ）が付いているかを返す（§14.3）。
func statHidden(st *unix.Stat_t) bool { return st.Flags&unix.UF_HIDDEN != 0 }

// statReadOnly は、上書き先が読み取り専用（§9.3。オーナーの書き込み権限がない、またはロック（UF_IMMUTABLE））かを返す。
func statReadOnly(st *unix.Stat_t) bool { return st.Mode&0o200 == 0 || st.Flags&unix.UF_IMMUTABLE != 0 }

// notLocalStat は、内容がローカルにない（読むと取得が始まる。iCloud などの SF_DATALESS）ファイルかを返す（§14.4）。
func notLocalStat(st *unix.Stat_t) bool { return st.Flags&unix.SF_DATALESS != 0 }
