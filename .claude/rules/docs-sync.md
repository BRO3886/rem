# Documentation Sync Rule

Every code change that affects CLI commands, flags, defaults, output formats, requirements, build targets, install behavior, or architecture MUST update all relevant documentation surfaces in the same PR before committing or pushing.

## Documentation Surfaces

Check every surface that applies to your change:

- `README.md` — features, install, requirements, command overview, date parsing, known limitations
- `CLAUDE.md` — architecture rules, conventions, build/release notes
- `skills/rem-cli/SKILL.md` — agent decision tree, gotchas, workflows
- `skills/rem-cli/references/commands.md` — full command & flag reference
- `skills/rem-cli/references/dates.md` — date parsing reference
- `website/content/docs/getting-started.md` — requirements, install methods, quick start
- `website/content/docs/commands.md` — website command & flag reference
- `website/content/docs/architecture.md` — internals, dependencies, ReminderKit bridge
- `website/content/docs/api.md` — Go API reference (`go-eventkit` struct/methods)
- `website/themes/rem-docs/layouts/index.html` — landing page copy, FAQ, install tabs
- `website/static/llms.txt` & `website/static/llms-full.txt` — LLM-readable docs

## Enforcement & Opt-Out

This repo enforces doc updates via `scripts/check-docs.sh` in:
- `.githooks/pre-push` (enabled with `make setup-hooks`)
- `.github/workflows/docs-check.yml` (PR merge check)
- `.claude/settings.json` (`PreToolUse` guard on push / PR commands)

If a code change is strictly internal (e.g., pure refactor, test-only change, or Go patch bump with zero documented impact), explain why in the commit/PR and include `[skip-docs]` in the commit message or PR body (or add the `skip-docs-check` PR label).
