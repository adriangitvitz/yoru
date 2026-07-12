;;; yoru-mode.el --- Major mode for the Yoru language -*- lexical-binding: t; -*-

;; Author: Yoru contributors
;; Keywords: languages, yoru
;; URL: https://github.com/adriangitvitz/yoru

;;; Commentary:

;; Minimal, dependency-free font-lock-based major mode for *.yr / *.yoru
;; files. Mirrors editor/neovim/syntax/yoru.vim so both editors agree on
;; what counts as a keyword, type, capability, etc.

;;; Code:

(defgroup yoru nil
  "Major mode for editing Yoru source."
  :group 'languages
  :prefix "yoru-")

(defcustom yoru-indent-offset 2
  "Indentation step for Yoru buffers (Yoru style: 2 spaces)."
  :type 'integer
  :group 'yoru)

;; ─── Keyword sets (kept aligned with editor/neovim/syntax/yoru.vim) ─────────

(defconst yoru--structure-keywords
  '("object" "blueprint" "actor" "agent" "tool" "mcp" "service" "pipeline"
    "protocol" "impl" "effect" "handle" "flow" "delegate"))

(defconst yoru--declaration-keywords
  '("fn" "let" "mut" "type" "enum" "union"))

(defconst yoru--concurrency-keywords
  '("spawn" "receive" "send" "emit" "yield"))

(defconst yoru--conditional-keywords '("if" "else" "match"))
(defconst yoru--repeat-keywords      '("for" "in" "while" "do"))
(defconst yoru--statement-keywords   '("return" "break" "continue"))
(defconst yoru--include-keywords     '("import" "export" "use" "where" "with"))
(defconst yoru--self-keywords        '("self" "super"))
(defconst yoru--reserved-keywords    '("async" "await"))

(defconst yoru--pipeline-stage-keywords
  '("stream" "partition" "merge" "window" "sink" "source" "transform"))

(defconst yoru--boolean-keywords '("true" "false"))
(defconst yoru--nil-keywords     '("nil"))

(defconst yoru--capability-keywords
  '("iso" "trn" "ref" "val" "box" "tag"))

(defconst yoru--builtin-types
  '("Int" "Float" "Bool" "String" "Bytes" "Void" "Self"
    "Result" "Ok" "Err" "Option" "Some" "None"
    "Stream" "Map" "List" "Object" "Request" "Response"
    "Order" "User" "Permission" "Role" "Resource"))

(defconst yoru--stdlib-namespaces
  '("HTTP" "JSON" "DB" "LLM" "Log" "Crypto" "Time" "Bytes" "Map" "List"
    "Collector" "Redis" "Rabbit" "SQS" "Kafka" "Supervisor" "Child"
    "CORS" "JWT" "RateLimit" "RequestLog" "HTTPProvider" "Resource"
    "Anthropic" "MockHTTP" "Postgres" "MySQL" "SQLite"
    "HL7Parser" "FHIRMapper" "FHIRStore"))

(defun yoru--keyword-regexp (keywords)
  "Build a `\\_<word\\_>' regex from KEYWORDS."
  (concat "\\_<" (regexp-opt keywords t) "\\_>"))

(defun yoru--namespace-regexp ()
  "Match a stdlib namespace ONLY when immediately followed by a dot."
  (concat "\\_<" (regexp-opt yoru--stdlib-namespaces t) "\\_>\\(?:\\.\\)"))

;; ─── font-lock keywords ─────────────────────────────────────────────────────

(defconst yoru-font-lock-keywords
  `(
    ;; Annotations: @route("..."), @doc("...")
    ("@[A-Za-z_][A-Za-z0-9_]*" . font-lock-preprocessor-face)

    ;; Stdlib namespace immediately before a dot (HTTP. / JSON. / DB.)
    (,(yoru--namespace-regexp) 1 font-lock-type-face)

    ;; Function definition: `fn <name>` — highlight name
    ("\\_<fn\\_>[[:space:]]+\\([A-Za-z_][A-Za-z0-9_]*\\)" 1 font-lock-function-name-face)

    ;; Type constructor call: `Name{` — capitalised identifier before `{`
    ("\\_<\\([A-Z][A-Za-z0-9_]*\\)\\_>[[:space:]]*{" 1 font-lock-type-face)

    ;; Capabilities (Pony-style: iso, trn, ref, val, box, tag) — like a type qualifier
    (,(yoru--keyword-regexp yoru--capability-keywords) . font-lock-type-face)

    ;; Built-in types (Int, Float, Result, Option, …)
    (,(yoru--keyword-regexp yoru--builtin-types) . font-lock-type-face)

    ;; Structure / declaration / concurrency / control-flow / module keywords
    (,(yoru--keyword-regexp yoru--structure-keywords)   . font-lock-keyword-face)
    (,(yoru--keyword-regexp yoru--declaration-keywords) . font-lock-keyword-face)
    (,(yoru--keyword-regexp yoru--concurrency-keywords) . font-lock-keyword-face)
    (,(yoru--keyword-regexp yoru--conditional-keywords) . font-lock-keyword-face)
    (,(yoru--keyword-regexp yoru--repeat-keywords)      . font-lock-keyword-face)
    (,(yoru--keyword-regexp yoru--statement-keywords)   . font-lock-keyword-face)
    (,(yoru--keyword-regexp yoru--include-keywords)     . font-lock-preprocessor-face)
    (,(yoru--keyword-regexp yoru--reserved-keywords)    . font-lock-keyword-face)
    (,(yoru--keyword-regexp yoru--self-keywords)        . font-lock-builtin-face)

    ;; Pipeline stage names (stream, partition, …) — function-like
    (,(yoru--keyword-regexp yoru--pipeline-stage-keywords) . font-lock-function-name-face)

    ;; Booleans + nil
    (,(yoru--keyword-regexp yoru--boolean-keywords) . font-lock-constant-face)
    (,(yoru--keyword-regexp yoru--nil-keywords)     . font-lock-constant-face)

    ;; Numbers: hex, float, int. Order matters — hex/float before int.
    ("\\_<0x[0-9a-fA-F]+\\_>"                                . font-lock-constant-face)
    ("\\_<[0-9]+\\.[0-9]+\\([eE][+-]?[0-9]+\\)?\\_>"          . font-lock-constant-face)
    ("\\_<[0-9]+[eE][+-]?[0-9]+\\_>"                         . font-lock-constant-face)
    ("\\_<[0-9]+\\_>"                                        . font-lock-constant-face))
  "Font-lock keywords for `yoru-mode'.")

;; ─── Syntax table ───────────────────────────────────────────────────────────
;; Strings: " ... " (single-line, with \" escapes — but emacs handles that
;; via standard string syntax). Comments: //... and /* ... */ (nestable).

(defconst yoru-mode-syntax-table
  (let ((st (make-syntax-table)))
    ;; Identifiers can include _
    (modify-syntax-entry ?_ "_" st)

    ;; Strings — only the double quote opens/closes a string
    (modify-syntax-entry ?\" "\"" st)
    (modify-syntax-entry ?\\ "\\" st)

    ;; Comments:
    ;;   /* … */   block comment  → 1=first char of 2-char start, 2=first char of 2-char end
    ;;   //  …    line comment    → 1=second char of 2-char start, b=line comment ender
    ;; The "124" sequence on `/` says: char-1 of `/*`, char-2 of `*/`, AND
    ;; char-1 of `//` line comment. The "b" on the newline ends a `//` line
    ;; comment without affecting `/* */`.
    (modify-syntax-entry ?/  ". 124b" st)
    (modify-syntax-entry ?*  ". 23"   st)
    (modify-syntax-entry ?\n "> b"    st)

    ;; Operators — punctuation class so word/symbol boundaries are sane
    (dolist (c '(?+ ?- ?% ?= ?< ?> ?! ?& ?| ?? ?@ ?: ?\; ?, ?.))
      (modify-syntax-entry c "." st))

    ;; Brackets
    (modify-syntax-entry ?\( "()" st)
    (modify-syntax-entry ?\) ")(" st)
    (modify-syntax-entry ?\[ "(]" st)
    (modify-syntax-entry ?\] ")[" st)
    (modify-syntax-entry ?\{ "(}" st)
    (modify-syntax-entry ?\} "){" st)
    st)
  "Syntax table for `yoru-mode'.")

;; ─── Indentation ────────────────────────────────────────────────────────────
;; Simple brace/bracket-driven indent. Not as smart as a real parser, but
;; matches what most Yoru code does: open `{` or `[` increases indent by
;; `yoru-indent-offset`, closing `}` or `]` decreases.

(defun yoru--indent-line ()
  "Indent current line as Yoru code."
  (interactive)
  (let ((indent-col
         (save-excursion
           (beginning-of-line)
           (cond
            ;; Top of buffer
            ((bobp) 0)
            ;; Closing brace/bracket — dedent one step from previous line
            ((looking-at-p "[[:space:]]*[]})]")
             (save-excursion
               (forward-line -1)
               (back-to-indentation)
               (max 0 (- (current-column) yoru-indent-offset))))
            ;; Otherwise inherit prev line's indent + (open-brace bump)
            (t
             (save-excursion
               (forward-line -1)
               (back-to-indentation)
               (let ((prev-indent (current-column)))
                 (end-of-line)
                 (if (looking-back "[[{(][[:space:]]*"
                                   (line-beginning-position))
                     (+ prev-indent yoru-indent-offset)
                   prev-indent))))))))
    (let ((point-offset (max 0 (- (current-column) (current-indentation)))))
      (indent-line-to indent-col)
      (when (> point-offset 0)
        (move-to-column (+ indent-col point-offset))))))

;;;###autoload
(define-derived-mode yoru-mode prog-mode "Yoru"
  "Major mode for editing Yoru source code."
  :syntax-table yoru-mode-syntax-table
  :group 'yoru
  (setq-local font-lock-defaults '(yoru-font-lock-keywords))
  (setq-local comment-start "// ")
  (setq-local comment-end "")
  (setq-local comment-start-skip "//+\\s-*\\|/\\*+\\s-*")
  (setq-local indent-line-function #'yoru--indent-line)
  (setq-local indent-tabs-mode nil)
  (setq-local tab-width yoru-indent-offset)
  (setq-local require-final-newline t))

;;;###autoload
(add-to-list 'auto-mode-alist '("\\.yr\\'"   . yoru-mode))
;;;###autoload
(add-to-list 'auto-mode-alist '("\\.yoru\\'" . yoru-mode))

(provide 'yoru-mode)
;;; yoru-mode.el ends here
