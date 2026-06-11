# xui-seller dashboard (web/)

React + Vite + TypeScript + Tailwind v4 + TanStack Query. Bilingual fa/en with **fa as default** and full RTL.

## Dev workflow

Two terminals:

```bash
# 1 — API on 127.0.0.1:8080
go run ./cmd/xui-seller --mode=api

# 2 — Vite dev server with /api proxied (cookies flow same-origin)
cd web && npm run dev
```

Production build (embedded into the Go binary via `web/embed.go`):

```bash
make web-build   # tsc --noEmit + vite build -> web/dist
make build       # go build embeds web/dist
# or both:
make release
```

`web/dist/index.html` is a **committed placeholder** so `go build` never needs Node. A local `make web-build` overwrites it — run `git restore web/dist/index.html` before committing (never commit build output).

## Conventions

- **RTL:** logical Tailwind utilities ONLY (`ms-*`, `me-*`, `ps-*`, `pe-*`, `start-*`, `end-*`, `text-start/end`). Never `ml-`, `mr-`, `pl-`, `pr-`, `left-`, `right-`, `text-left/right`. Check: `grep -rE "\b(ml-|mr-|pl-|pr-|text-left|text-right)" src` must stay empty.
- Numeric/hash/wallet/email content renders inside `<LTRCell>` (or `dir="ltr"` + mono) so bidi never reorders it. Truncate hashes in JS (`truncateMiddle`), not CSS.
- Directional icons get `rtl:-scale-x-100`.
- **Money:** API speaks integer micro-USDT. All conversion through `lib/money.ts` (string math, no floats). Inputs use `inputMode`, never `type="number"`; Persian digits normalize via `lib/digits.ts`.
- **Secrets are write-only:** the API returns `*_set` flags + last-4 hints, never values. An empty secret field on save means "keep stored" — clearing a secret to empty is intentionally unsupported.
- **i18n:** flat dot-keys in `src/locales/{en,fa}.json`. `en.json` defines the key set; a missing key in `fa.json` is a **compile error** (see `src/i18n.tsx`).
- API contracts mirror `internal/api/*.go` in `src/api/types.ts` — change them together.

## Tests

`npm test` runs vitest over `lib/money.ts` + `lib/digits.ts` (the money math is where a frontend bug costs real funds). Type-checking runs inside every `npm run build`.
