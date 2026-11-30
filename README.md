# goda-cmp-ext-ripgrep.vim

[日本語](README.ja.md)

> [!NOTE]
> goda-cmp.vim itself is under active development, so the API of this plugin
> may change to follow it.

A ripgrep source for [goda-cmp.vim](https://github.com/Shougo/goda-cmp.vim).

It completes the words found in the files of the project with
[ripgrep](https://github.com/BurntSushi/ripgrep) (`rg`), as
[blink-ripgrep.nvim](https://github.com/mikavilpas/blink-ripgrep.nvim) does
for blink.cmp. rg runs in the plugin process, and only the words come back to
the editor, so the editor does not stop however large the output of rg is.

- The word before the cursor is a run of ASCII letters, digits, `_` and `-`,
  starting with a letter or a digit. The boundaries of the search are those
  of ASCII, so the candidate from `Neovimの設定` is `Neovim`, not the
  whole phrase. A trailing `-` is not a part of a word.
- The project is the nearest directory above the file of the buffer that has
  `.git` (`RootMarkers`). Without one, it is the current directory.
- rg is stopped when enough distinct words are found (`MaxWords`), and when
  the request is superseded by the next keystroke.
- The preview shows the lines around the place where the word was found
  first. `ripgrep.Data` in the UserData of each candidate has the path, the
  line and the column.

## Differences from blink-ripgrep.nvim

blink-ripgrep.nvim reads the `--json` output of rg in Lua, on the main thread
of Neovim. That output carries the whole line of every match, so a file made
of one long line (a minified JSON, a dump) makes megabytes of it for a few
words, and the editor stops while they are decoded.

This source asks rg for the matched words only (`--only-matching`), reads them
as they arrive, and keeps each word once, in the plugin process. The editor
receives the distinct words alone, however long the lines are.

## Installation

Install it with your plugin manager next to goda-cmp.vim. With
`g:goda#workspace` (goda-pm.vim sets it), `goda#build()` builds your
configuration with the installed plugin. Otherwise, add it to the Go module of
your configuration:

```sh
go get github.com/delphinus/goda-cmp-ext-ripgrep.vim
```

rg must be in `$PATH`.

## Configuration

In the `main.go` of your configuration:

```go
import (
	"github.com/Shougo/goda-cmp.vim/cmp"

	"github.com/delphinus/goda-cmp-ext-ripgrep.vim/ext/source/ripgrep"
)

func main() {
	b := cmp.New()
	// ...
	b.AddSource(ripgrep.New(ripgrep.Params{
		// Do not search the whole home directory when a buffer has no project.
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

| Field | Default | Description |
|---|---|---|
| `Command` | `"rg"` | The rg executable. |
| `RootMarkers` | `[".git"]` | The names whose directory is the root of the project. |
| `IgnoreRoots` | none | The roots not to search, such as `"~"`. |
| `AdditionalPaths` | none | Searched as well as the root. |
| `MinLength` | `3` | The length of the word before the cursor, in bytes, before which nothing is searched. |
| `MaxWords` | `200` | rg is stopped when this many distinct words are found. The answer is then incomplete, and asked again as more is typed. |
| `MaxFileSize` | `"1M"` | `--max-filesize` of rg. |
| `Case` | `"ignore"` | `"ignore"`, `"smart"` or `"sensitive"`. |
| `ContextLines` | `5` | The lines shown above and below the match in the preview. |
| `ExtraArgs` | none | Added to the arguments of rg, before the pattern (`--glob=!*.min.js`, etc.). |

## License

MIT, see LICENSE.
