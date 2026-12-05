# Report templates

Later work packages copy these templates into the package directory and fill them in:

- `TEST-REPORT.md` — unit, integration, end-to-end, live, user-perspective, and performance evidence, including failures and negatives
- `BUILD-REPORT.md` — what was built, commands, test results, evidence, and honest negatives
- `COMPLETION-REPORT.md` — done / partial / missing against the design sections a package claims to close

Filled reports belong in the package directory (`services/api/BUILD-REPORT.md`, `endpoint/agent/TEST-REPORT.md`, and so on). The files in `docs/templates` stay templates. Do not record package results by editing `docs/templates`.

The monorepo scaffold (WP0.5 component 1) has no package subdirectory. Its filled reports live at the repository root: `BUILD-REPORT.md` and `TEST-REPORT.md`.

Copy a template per report. Leave sections that do not apply filled with what was not run and why, rather than deleting the heading.
