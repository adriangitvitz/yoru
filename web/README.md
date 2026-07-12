# Yoru website

A static documentation site for the Yoru programming language. Modelled on
[c3-web](https://github.com/c3lang/c3-web) but built as plain HTML/CSS/JS:
no build step, no framework, no Python toolchain required.

## Run locally

```sh
cd web
python3 -m http.server 8000
# open http://localhost:8000
```

## Layout

```
web/
├── index.html                # landing page (hero, code tabs, features)
├── docs/index.html           # single-page documentation
└── assets/
    ├── css/style.css         # dark + light themes, validated palette
    ├── js/main.js            # theme toggle, code tabs, TOC scroll-spy
    └── img/
        ├── logo.svg
        └── favicon.svg
```

## Theme

- **Dark** is the default, matching Yoru's "night" identity (deep blue-violet
  background `#0b0d14`, violet + cyan + amber accents).
- **Light** is a warm, paper-like palette (`#fbfaf7` background).
- Toggle in the top-right corner; choice persists via `localStorage`.

## Editing content

The documentation is one large file: `docs/index.html`. Sections are
addressable by anchor IDs (`#effects`, `#agents`, …) and the left sidebar
plus right-side overview both link to those anchors. Adding a section
means:

1. Add the `<h2 id="...">` heading and content under the `docs-content` main.
2. Add a `<li><a href="#...">…</a></li>` to the relevant `<aside class="toc-sidebar">` group.
3. Optionally add to `<aside class="toc-right">`.

The scroll-spy in `main.js` highlights whichever sidebar entry matches the
section currently in view, with no extra wiring needed.
