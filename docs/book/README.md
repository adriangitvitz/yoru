# Yoru Book

The Yoru language guide, rendered with [mdbook](https://rust-lang.github.io/mdBook/).

## Build

```sh
cd docs/book
mdbook build
```

The HTML site lands in `docs/book/book/` (gitignored).

## Live preview

```sh
cd docs/book
mdbook serve --open
```

Watches the source, rebuilds on save, opens your default browser at
`http://localhost:3000`.

## Layout

```
docs/book/
├── book.toml      # mdbook configuration
├── src/
│   ├── SUMMARY.md            # table of contents
│   ├── introduction.md
│   ├── getting-started/
│   ├── tour/
│   ├── effects/
│   ├── concurrency/
│   ├── pipelines/
│   ├── agents/
│   ├── services/
│   ├── stdlib/
│   └── appendix/
└── book/                     # build output (gitignored)
```

For the design rationale, see `../SPECS.md`. This book is the
practical surface area — the single source of truth for how the
language is actually used. (`../USAGE.md`, the pre-book reference, now
just redirects here.)
