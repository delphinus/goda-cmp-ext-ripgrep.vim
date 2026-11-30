# goda-cmp-ext-ripgrep.vim

[English](README.md)

> [!NOTE]
> goda-cmp.vim 自体が開発の途中のため、それに合わせてこのプラグインの API も変わることがあります。

[goda-cmp.vim](https://github.com/Shougo/goda-cmp.vim) 用の ripgrep のソース。

プロジェクトのファイルにある語を [ripgrep](https://github.com/BurntSushi/ripgrep) (`rg`) で探して補完する。blink.cmp での [blink-ripgrep.nvim](https://github.com/mikavilpas/blink-ripgrep.nvim) に当たる。rg はプラグインのプロセスで動かし、エディタに返すのは語だけなので、rg の出力がどれだけ大きくてもエディタは止まらない。

- カーソルの前の語は、英字か数字で始まる ASCII の英数字・`_`・`-` の連なり。検索の語の境界も ASCII のものにするので、`Neovimの設定` から出る候補は句全体ではなく `Neovim` になる。末尾の `-` は語に含めない。
- プロジェクトは、バッファのファイルから上へ辿って最初に `.git` (`RootMarkers`) があるディレクトリ。無ければカレントディレクトリ。
- 重複を除いた語が十分に集まったとき (`MaxWords`) と、次のキー入力で要求が古くなったときに rg を止める。
- プレビューには、その語が最初に見つかった場所の前後の行を出す。各候補の UserData の `ripgrep.Data` に、パス・行・桁がある。

## blink-ripgrep.nvim との違い

blink-ripgrep.nvim は rg の `--json` の出力を、Neovim のメインスレッドの Lua で読む。この出力には一致した行が丸ごと入るので、1 行の長いファイル (minify した JSON やダンプ) があると、数語のために数 MB になり、それを解析するあいだエディタが止まる。

このソースは一致した語だけを rg に出させ (`--only-matching`)、届いた順に読み、同じ語は 1 つにまとめる。ここまでをプラグインのプロセスで行うので、行がどれだけ長くても、エディタが受け取るのは重複を除いた語だけになる。

## インストール

プラグインマネージャで goda-cmp.vim と一緒に入れる。`g:goda#workspace` があれば (goda-pm.vim が設定する)、`goda#build()` は入れたプラグインで設定をビルドする。そうでなければ、設定の Go のモジュールに足す:

```sh
go get github.com/delphinus/goda-cmp-ext-ripgrep.vim
```

rg が `$PATH` にあること。

## 設定

設定の `main.go` で:

```go
import (
	"github.com/Shougo/goda-cmp.vim/cmp"

	"github.com/delphinus/goda-cmp-ext-ripgrep.vim/ext/source/ripgrep"
)

func main() {
	b := cmp.New()
	// ...
	b.AddSource(ripgrep.New(ripgrep.Params{
		// プロジェクトの無いバッファでホームディレクトリ全体を探さない。
		IgnoreRoots: []string{"~"},
	}))
	b.PatchGlobal(cmp.Config{
		Sources: []string{"around", "buffer", "ripgrep"},
		SourceOptions: map[string]cmp.SourceOption{
			"ripgrep": {MinAutoCompleteLength: new(4)},
		},
	})
	b.Main()
}
```

### Params

| フィールド | 既定 | 説明 |
|---|---|---|
| `Command` | `"rg"` | rg の実行ファイル。 |
| `RootMarkers` | `[".git"]` | これがあるディレクトリをプロジェクトのルートにする。 |
| `IgnoreRoots` | 無し | 探さないルート (`"~"` など)。 |
| `AdditionalPaths` | 無し | ルートと一緒に探す。 |
| `MinLength` | `3` | カーソルの前の語がこのバイト数に満たないあいだは探さない。 |
| `MaxWords` | `200` | 重複を除いた語がこれだけ集まったら rg を止める。そのときの答えは不完全とし、さらに打つと聞き直す。 |
| `MaxFileSize` | `"1M"` | rg の `--max-filesize`。 |
| `Case` | `"ignore"` | `"ignore"`・`"smart"`・`"sensitive"` のどれか。 |
| `ContextLines` | `5` | プレビューで一致した行の上下に出す行数。 |
| `ExtraArgs` | 無し | rg の引数に、パターンの前に足す (`--glob=!*.min.js` など)。 |

## ライセンス

MIT。LICENSE を参照。
