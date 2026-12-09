---
name: distill-session
description: >-
  Retrospectively distills conclusions, architectural decisions, bug root causes, and reusable engineering patterns from the active conversation or session transcript into atomic OKF v0.3 wiki notes with diagrams. Unifies session distillation and vk-wiki workflows across loose multi-level vaults. Use when the user asks to summarize, remember, or archive session knowledge into the wiki (总结知识、沉淀会话、归档到wiki), or after finishing a complex design/debug task. Don't use for ingesting external files or URLs (use ingest) or read-only lookups (use vault-query).
---

# Distill Session (`/distill-session`)

Transform session discoveries into concise, durable, diagram-backed OKF v0.3 wiki notes without turning transcripts into raw chat logs.

---

## Step 1: Locate Vault & Gather Session Material

1. Resolve the active vault via `$KC_VAULT_PATH` -> `$OBSIDIAN_VAULT_PATH` -> upward workspace search (`index.md` + `wiki/`). (In this workspace, if unconfigured, inspect `Ficus-KB/wiki/` only when requested by the user.)
2. Scan the active conversation (or compact transcript at `<appDataDir>/brain/<conversation-id>/.system_generated/logs/transcript.jsonl`, or extract via `../../scripts/extract_source.py session <jsonl>`) for durable takeaways:
   - Architectural decisions **and rejected alternatives with reasons**
   - Root causes and verified fixes from debugging
   - Measured benchmarks, CLI workflows, and reusable code patterns
   - Exclude transient chatter, unverified speculation, and secrets/private paths

---

## Step 2: Split Into Atomic Topics & Check Duplicates

1. Split distinct, independently reusable concepts into separate `kebab-case` (or clear topic-named) `.md` notes inside the closest existing domain folder (`wiki/llm/`, `wiki/agents/`, `wiki/storage/`, `wiki/engineering/`, `wiki/specs/`, or OKF `wiki/concepts/`, `wiki/entities/`, `wiki/patterns/`). Avoid creating redundant top-level folders unless the user asks for one.
2. Run duplicate & overlap detection before creating each candidate note:
   ```bash
   python ../../scripts/vault_query.py "<Candidate Note Title>" --vault <vault> --check-duplicate --json
   ```
   - `exists` / `probable`: enrich the existing note cleanly rather than spawning duplicates.
   - `unknown`: author a new atomic note.
3. **Contradiction Sweep**: If a session finding refutes an outdated claim in existing living notes, preview a Write-Correctness sweep before applying:
   ```bash
   python ../../scripts/vault_correct.py "<corrected fact>" --stale "<old claim>" --target "<authoritative note>" --vault <vault>
   ```

---

## Step 3: Author Note With Core Takeaway & Diagram

Each distilled note MUST include:
1. **OKF v0.3 YAML Frontmatter** (omit `verified:` until human review):
   ```yaml
   ---
   type: concept # or entity | pattern | playbook | specification
   title: "Clear Note Title"
   description: "One-sentence summary (20-40 chars/words) for index & BM25."
   created: "YYYY-MM-DD"
   updated: "YYYY-MM-DD"
   tags:
     - domain/topic
   sources:
     - id: session-YYYY-MM-DD
       resource: "session://YYYY-MM-DD/<topic-slug>"
       title: "Session: <Topic>"
   generated: { by: "wiki-skills/distill-session", at: "YYYY-MM-DDTHH:MM:SSZ" }
   status: stable
   ---
   ```
2. **Bold 1-Sentence Core Conclusion** directly under `# Title` so a reader grasps the point in 5 seconds.
3. **Plain-Language Context & Verified Details**: problem solved, rejected options, exact commands/numbers observed (never invent unverified facts).
4. **At Least One Visual Diagram**: crisp ASCII/Unicode box diagram (` ```text `) and/or **Mermaid** flowchart/sequence diagram.
5. **Key Takeaways & Reciprocal Related Links**: bullet list + related notes linked via `[[Target]]` or relative `.md` links (never escape `|` in Markdown tables).

---

## Step 4: Update Indexes, Log & Lint

1. Register new/updated notes in the target folder's `index.md` / `README.md` (keep sub-`index.md` frontmatter-free).
2. Prepend a concise bullet under `## YYYY-MM-DD` in `<vault>/log.md`:
   `- **distill** | Compiled <N> session note(s): ...`
3. Verify graph health:
   ```bash
   python ../../scripts/vault_lint.py <vault> --json
   ```
   Report created/updated files, domain categories, index status, and lint outcome to the user.
