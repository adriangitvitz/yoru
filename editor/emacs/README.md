# Yoru syntax highlighting for Emacs

A minimal, dependency-free major mode for the Yoru language. Mirrors
`editor/neovim/syntax/yoru.vim` so both editors agree on what counts as a
keyword, type, capability, etc.

## Install

### Doom Emacs

Add to `~/.config/doom/config.el`:

```elisp
(add-to-list 'load-path "/path/to/yoru/editor/emacs")
(require 'yoru-mode)
```

Restart Emacs (or `M-x doom/reload`).

### Vanilla Emacs

Add to `~/.emacs.d/init.el`:

```elisp
(add-to-list 'load-path "/path/to/yoru/editor/emacs")
(autoload 'yoru-mode "yoru-mode" "Major mode for Yoru" t)
(add-to-list 'auto-mode-alist '("\\.yr\\'"   . yoru-mode))
(add-to-list 'auto-mode-alist '("\\.yoru\\'" . yoru-mode))
```

## Verify

Open any `*.yr` file. `M-x describe-variable major-mode RET` should show
`yoru-mode`.

## What's covered

- Comments: `//` line and `/* */` block (nestable via `*` syntax class)
- Strings with `\n \t \r \\ \" \0` escapes
- Numbers: integer, float, hex
- Keywords: structure (`actor`, `object`, `pipeline`, …), declaration
  (`fn`, `let`, `mut`, …), concurrency (`spawn`, `receive`, `send`, …),
  control flow, modules
- Reference capabilities (`iso`, `trn`, `ref`, `val`, `box`, `tag`)
- Built-in types (`Int`, `Float`, `Result`, `Option`, …)
- Stdlib namespaces highlighted only when followed by `.`
- Annotations: `@route("...")`, `@doc("...")`
- `fn <name>` function-definition highlight
- `Name{` type-constructor highlight
- 2-space brace-aware indent

## What's not covered

This is font-lock only. For real semantics (jump-to-definition, completion,
type info) plug in the Yoru LSP when it exists.
