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

The site is a single landing page. The documentation lives in the mdBook
under `docs/book/`, and the landing links to its chapters on GitHub.

The code tabs on the landing are real Yoru programs. After editing one,
copy its text into a `.yr` file and run `yoru check` on it.
