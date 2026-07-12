# Yoru syntax highlighting for Neovim

A minimal, dependency-free vim-regex syntax for the Yoru language. Drop
the three files into your Neovim runtime path and `*.yr` files light up.

## Install

```sh
mkdir -p ~/.config/nvim/{ftdetect,syntax,ftplugin}
cp ftdetect/yoru.vim  ~/.config/nvim/ftdetect/
cp syntax/yoru.vim    ~/.config/nvim/syntax/
cp ftplugin/yoru.lua  ~/.config/nvim/ftplugin/
```

Open any `*.yr` file. Verify the filetype was detected:

```vim
:setlocal filetype?
```

You should see `filetype=yoru`. If you see `filetype=` (empty), the
`ftdetect` file did not load — restart Neovim.

## What you get

| Token class                  | Examples                                                                  | Highlight group |
|------------------------------|---------------------------------------------------------------------------|-----------------|
| Structural keywords          | `object`, `actor`, `agent`, `tool`, `mcp`, `service`, `pipeline`, ...    | `Structure`     |
| Declaration keywords         | `fn`, `let`, `mut`, `type`, `enum`, `union`                              | `Keyword`       |
| Concurrency keywords         | `spawn`, `receive`, `send`, `emit`, `yield`                              | `Keyword`       |
| Control flow                 | `if`, `else`, `match`, `for`, `while`, `return`, `break`, `continue`     | `Conditional`/`Repeat`/`Statement` |
| Reference capabilities       | `iso`, `trn`, `ref`, `val`, `box`, `tag`                                  | `StorageClass`  |
| Built-in types               | `Int`, `Float`, `Bool`, `String`, `Bytes`, `Result`, `Option`, `Stream`, ... | `Type`        |
| Stdlib namespaces            | `HTTP.`, `JSON.`, `DB.`, `Log.`, `Crypto.`, `Time.`, `Map.`, ...          | `Type`          |
| Effect names inside `effect [...]` | `HTTP`, `DB`, `LLM`, `Log`, `Crypto`, ...                            | `Type`          |
| Annotations                  | `@doc("...")`, `@route("...")`                                           | `PreProc`       |
| Yoru operators               | `->`, `=>`, `\|>`, `<-`, `?`, `??`, `...`                                | `Operator`      |
| Strings / numbers / comments | `"hello"`, `42`, `3.14`, `//`, `/* ... */`                                | usual           |

## Customising colours

The syntax file links to standard highlight groups (`Keyword`, `Type`,
`Function`, ...). To tweak the colours, override those groups in your
colourscheme:

```lua
vim.api.nvim_set_hl(0, "yoruCapability", { fg = "#a3be8c", italic = true })
vim.api.nvim_set_hl(0, "yoruNamespace",  { fg = "#88c0d0" })
```

The full list of Yoru-specific groups lives at the bottom of
`syntax/yoru.vim` under "Highlight links".

## Updating filetype detection from `init.lua`

The ember-based config in this repository already calls
`vim.filetype.add(...)`. If you prefer to register Yoru there instead
of copying `ftdetect/yoru.vim`, append the extension to your existing
table:

```lua
vim.filetype.add({
  extension = {
    yr   = "yoru",
    yoru = "yoru",
    -- ...other entries...
  },
})
```

You still need `syntax/yoru.vim` and `ftplugin/yoru.lua` in their
respective directories. Lua-based `vim.filetype.add` only handles
detection — the syntax file is what actually colourises the buffer.

## Tree-sitter (optional upgrade)

Your Neovim config uses `nvim-treesitter` on the `main` branch. Yoru
does not have a tree-sitter parser yet. Building one requires:

1. A `tree-sitter-yoru` grammar repository with a `grammar.js`.
2. Compiling the generated C source into `~/.local/share/nvim/site/parser/yoru.so`.
3. A `queries/yoru/highlights.scm` query file.

That is roughly two to three days of work for a thorough grammar.
**The vim-regex syntax shipped here covers everything in the Yoru
language guide today.** Pick up tree-sitter only when you need
semantic features (incremental folding, language-aware text objects,
nested code blocks inside strings).

If you do build one, the keyword list in `syntax/yoru.vim` and
`docs/book/src/appendix/keywords.md` is the source of truth — keep
them in sync.

## Troubleshooting

**`:setlocal filetype?` reports empty.** The ftdetect file didn't
load. Restart Neovim. If it still doesn't fire, run
`:filetype detect` after opening a `*.yr` file.

**Colours look bland.** Your colourscheme may not define every group.
Try a richer scheme (e.g. `gruvbox`, `nord`, `tokyonight`) or override
the Yoru-specific groups as shown above.

**One keyword is wrong (e.g. you renamed something).** The lexer's
keyword list is in `lexer/token.go` of the main repo. Cross-reference
that list with `syntax/yoru.vim` when adding language features.
