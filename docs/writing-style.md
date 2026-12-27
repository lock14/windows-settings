# Documentation architecture and technical writing style

Technical documentation in `windows-settings` prioritizes cognitive efficiency, scannability, and long-term accuracy.
It communicates system mental models and mechanical precision without marketing prose, conversational filler, or
typographic clutter.

These guidelines synthesize the Google Developer Documentation Style Guide, Matthew Butterick's *Practical Typography*,
Diátaxis, Barbara Minto's *Pyramid Principle*, and Chris Beams' Git commit conventions. Apply these six principles
across Markdown documentation, agent rules, pull requests, issues, code comments, and commit messages.

## Principle I: intent-driven architecture (Diátaxis and macro-to-micro flow)

Separate documentation by reader intent rather than mixing tutorials, lookup tables, and design history in one stream:

- **Quick start (Tutorial)**: Provide the shortest command sequence to reach a working state. Omit alternative flags,
  edge cases, and architectural history.
- **Task guides (How-to)**: Write goal-oriented recipes in the imperative mood for readers who know the basics.
- **Lookup tables (Reference)**: Present austere, factual tables and schemas that mirror the codebase without narrative
  prose.
- **Architecture (Explanation)**: Explain system topology, design rationale, and trade-offs, ordered from macro mental
  model down to runtime mechanics and concrete toolchains:
  - **Tier 1 (mental model and spatial architecture)**: System topology, geometry, layout, and purpose, such as
    Inverted-T 3-pane versus 2-pane geometry and session isolation.
  - **Tier 2 (first-principles structural layers)**: Conceptual decoupling and behavioral tiers, such as the four
    keybinding layers.
  - **Tier 3 (runtime engines and automation)**: Execution mechanics, event loops, caching, and edge-case mitigation,
    such as pure-stdlib Win32 Named Pipe MsgPack-RPC synchronization and non-destructive pane parking.
  - **Tier 4 (toolchains, plugins, and integrations)**: Concrete tool configurations, LSP servers, syntax parsers, and
    terminal fragment integrations.

Apply progressive disclosure across the multi-document layout:

- **Onboarding** (`README.md`): Stay under 300 lines with zero directory trees and zero maintainer sections.
- **Task guides** (`docs/ide-guide.md` and `docs/customization.md`): Explain daily workflows in plain English.
- **Unified lookup** (`docs/reference.md`): Consolidate all searchable multi-column tables without duplicating them in
  `README.md`.
- **Internals** (`CONTRIBUTING.md` and `docs/*-architecture.md`): Host repository layout, verification commands, and
  deep subsystem mechanics.

## Principle II: dual representation rule (prose and lookup tables)

Interactive keybindings, CLI flags, environment variables, and shell shortcuts must never appear exclusively inside
paragraph prose. Represent each surface in two places:

- **Conceptually**: Within its structural section in user guides, explaining how it fits the workflow, why the mapping
  exists, and how it avoids conflicts.
- **Tabularly**: Within a dedicated reference table in
  [IDE workspace keybindings and navigation](reference.md#ide-workspace-keybindings-and-navigation) or
  [Git and shell shortcuts](reference.md#git-and-shell-shortcuts), using sentence-case column headers.

Use tables only for genuine two-dimensional data. Never create single-column tables.

## Principle III: the non-accretion rule (holistic maintenance)

When adding or changing features, never append an isolated bullet point or trailing note to the end of an existing
section. Review the surrounding section holistically instead:

- Integrate the change into its proper architectural tier or lookup table.
- Prune superseded or redundant statements so the document reads as a single cohesive draft.

## Principle IV: high information density and zero fluff

Every paragraph should deliver verified technical signal with minimal reading friction:

- **No marketing or conversational filler**: Omit hype terms and preambles.
- **Concrete semantic payload**: State exact technical nouns, flags, paths, key combinations, and deterministic
  present-tense runtime behaviors rather than vague future-tense promises.
- **Inverted Pyramid**: Lead every section, summary, or change description with one or two short sentences stating the
  high-level takeaway, then reveal supporting specifics below.
- **One idea per sentence**: Keep each sentence focused on a single primary thought (roughly 15 to 25 words).
- **Zero aspirational documentation**: Document only behavior verified against the current codebase and test suite.

## Principle V: typography and formatting restraint

Apply uniform formatting restraint across every Markdown document:

- **One format per span**: Never combine bold, italics, code font, or hyperlinks on the same text. Never bold
  first-column table cells.
- **Strict role separation**: Reserve backticks for literal code, commands, flags, paths, `snake_case` identifiers, and
  keyboard shortcuts. Reserve `**...**` for UI labels and run-in headings followed by a colon (`:`). Reserve italics
  for first-use term definitions and standalone work titles.
- **Sentence case headings**: Use sentence case for headings and table headers with no trailing punctuation, surround
  every heading with blank lines, and never leave a heading empty before a sibling heading.
- **No decorative symbols, Latin abbreviations, or math arrows in prose**: Omit decorative emojis, GitHub shortcodes,
  horizontal rules (`---`), ASCII arrows, prose slashes, ampersands, plus connectors, and Latin abbreviations.
- **PowerShell backtick escaping**: Because `` ` `` is PowerShell's escape character, never pass Markdown backticks
  inside double-quoted strings in `pwsh`. Use `--body-file <path>`, `git commit -F <path>`, or single-quoted
  `@' ... '@` here-strings.
- **Line wrapping and code fences**: Wrap tracked Markdown files at 120 columns, source comments at 80 columns, and
  commit bodies at 72 columns. Tag every opening fenced code block with a language identifier.

## Principle VI: surface-specific standards

Each repository text surface serves a distinct audience and structural contract:

- **READMEs**: Open with a concise summary and platform list, followed by quick start, first-five-minute workflows,
  documentation map, and troubleshooting. Keep maintainer internals out of `README.md`.
- **Agent rules and skills**: Keep root `AGENTS.md` at 150 lines or fewer and under 24,000 bytes. Scoped rules in
  `.agents/rules/*.md` are self-contained with YAML frontmatter under 24,000 bytes. Skills in
  `.agents/skills/<name>/SKILL.md` stay under 500 lines.
- **Pull requests and commits**: Use imperative capitalized subjects targeting 50 characters (hard cap 72) with no
  trailing period, explaining why before what, and update PR bodies via `gh pr edit --body-file <path>`.
