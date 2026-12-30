# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

"PagePilot": a Facebook multi-Page CRM (inbox, scheduled posts, broadcasts, competitor research, AI replies) **plus** a website/store builder
(drag-and-drop storefronts with products, orders, analytics, SEO, ad tracking). Go/Gin/GORM API in `backend-go/`, Vue 3 + Vite + Tailwind v4
SPA in `web-vue/`, PostgreSQL. Production: backend on Render, frontend on Cloudflare Pages (+ Pages Functions), database on Neon.
Code comments, UI text and docs are written in **Vietnamese**; the user writes Vietnamese — reply in Vietnamese. Commit/push only after the user
explicitly says so ("có").

`docs/*.md` has one design doc per feature area (tenancy, site-pages, site-seo, product-templates, product-variants, media-storage, analytics,
ad-tracking, inbox-crm, legal-pages, site-shop-pages, manual-payments, site-editor-drag, sales-features, seo-audit-themes, auto-post, auto-content, quet-bai, video-studio, ads-manager, mobile-app, sheet-import-export). Read the relevant one before changing that area — they record invariants and gotchas.

## Commands

Database for local dev: `docker compose up -d postgres` (repo root, `fbcrm` / `fb_multipage_crm` on :5432 — matches the default `DATABASE_URL`).

Backend (`backend-go/`, config from env, `.env.local` is loaded first and wins over `.env`):
```bash
go run ./cmd/server                 # :8080
go build ./... && go vet ./internal/handlers
gofmt -l <your files>               # many repo files are CRLF → gofmt flags them all; only gofmt -w files you created
```
Tests: most handler tests are integration tests that **skip unless `TEST_DATABASE_URL` is set**, and the database name must end in `_test`
(tests TRUNCATE tables). Use a private DB per session, e.g. `CREATE DATABASE fbcrm_<x>_test`, and `-p 1`:
```bash
TEST_DATABASE_URL="postgres://fbcrm:fbcrm_secret_password@localhost:5432/fbcrm_x_test?sslmode=disable" \
  go test ./internal/handlers -run 'Review|VideoReviews' -count=1 -v       # single test / pattern
go test ./internal/handlers -run UICatalog                                 # no DB needed: catalogue vs en.json consistency
```
Every `newXEnv()` opens a new pool and never closes it, and Docker Postgres has `max_connections=100`: stop any running e2e server before
`go test ./internal/handlers`, and don't run two test processes against the same DB (they TRUNCATE each other).

Frontend (`web-vue/`):
```bash
npm run dev                         # :5173, proxies /api /uploads /ws to :8080
npm run build                       # vite build only — does NOT type-check
npx vue-tsc --noEmit -p tsconfig.app.json   # type-check (noUnusedLocals/Parameters are on)
npm run i18n:extract                # regenerate the admin UI string catalogue (see "Two i18n systems")
npm run i18n:check                  # exit 1 if any catalogue string lacks an English translation
node scripts/test-seo-functions.mjs # Cloudflare Function logic with fake fetch (no Cloudflare needed)
node scripts/e2e-ad-tracking.mjs    # full browser e2e (real backend + vite build + headless Edge over raw CDP); reuse its CDP/launch() helpers for new e2e
```
API base URL for the web build comes from `VITE_API_BASE_URL` (falls back to the hosted Render URL — set it for local builds). Other build-time
vars: `VITE_APP_HOSTS` (hostnames that are the app, not a customer domain), `VITE_SUPPORT_EMAIL` + `VITE_OPERATOR_NAME` (legal pages).
Use `src/lib/api.ts` (axios, auth interceptors); `src/services/api.ts` is an unused leftover.

## Backend architecture

- **Boot** (`cmd/server/main.go`): the HTTP port opens immediately with a "maintenance" engine; `database.ConnectWithRetry` runs in a goroutine and,
  once Postgres answers, atomically swaps in the real router from `buildRouter`. While the DB is down (e.g. Neon quota) every API returns 503 with
  a readable reason; it self-heals without redeploy. All routes are declared in `buildRouter`; DB uses `PreferSimpleProtocol` (Neon PgBouncer).
- **No migration files** (`migrations/` is empty). Schema is `AutoMigrate`d from handler constructors / `migrateX(db)` helpers (e.g. `migrateReviews`),
  plus idempotent data fixes (`MigrateTenancy`, page-model auto-migration). New tables: add the model in `internal/models`, call `AutoMigrate` +
  any raw-SQL indexes from a `migrateX` invoked in `NewStorefrontHandler`, and add the table to the TRUNCATE list in `product_media_test.go`.
  **GORM trap:** a `default:true` tag on a bool turns an explicit `false` into `true` on `Create` — don't put a default on bool columns you create as false.
- **Handlers** are methods on a few big structs in `internal/handlers` (`StorefrontHandler` is the website/store one and spans ~40 files
  `site_*.go`, `shop_*.go`, `product_*.go`, `analytics*.go`); the AI helper (`AIHandler.callUniversalChatAI`) is injected as `h.AI`.
- **Multi-tenancy** (`middleware.Tenancy`, `handlers/tenancy.go`, `docs/tenancy.md`): each account = one customer = one workspace; staff act inside the owner's
  workspace; admin sees everything and can "view as customer" (read-only, `X-Workspace` header). Route groups chain `jwt, tenant, RequireFeature(...)`;
  handlers must scope by `wsID(c)` / `extractUserID(c)` / `loadOwned(c)` — never trust ids from the client. `OwnerOnly()` guards payments, domains, deletes.
- **Storefront content model** (`docs/site-pages.md`): a site's pages are JSON arrays of `blocks` stored as **draft** and **published** copies
  (`storefront_pages.draft_blocks_json` / `published_blocks_json`; header/footer/announcement are a shared block set). The owner edits drafts;
  customers only see published. `sanitizeBlocksJSON` (`site_handler.go`) is the server-side gate: unknown block types (`allowedBlockTypes`), oversize
  or unsafe links/HTML are rejected or rewritten. **Live** data (products, categories, reviews, orders) is *not* draft/publish.
- **Outbound HTTP to user-supplied URLs** (product import, review import, image localization) must go through `newSafeHTTPClient` / `fetchLimited`
  (`safe_http.go`, SSRF guard) and be rate-limited with `allowImport(uid)`.
- **Media**: images live in Postgres unless S3/R2 env vars are set (`internal/storage`); video upload needs S3/R2 (`docs/media-storage.md`).
- Public (no-auth) storefront API is `/api/v1/storefront/public/*` and accepts any origin; admin APIs use the CORS allow-list in `main.go`.

## Frontend architecture

- **One SPA, two worlds** (`src/router/index.ts`): the admin app (auth-guarded views, `AppShell`) and the public storefront (`PublicStoreView`, `PublicPageView`,
  `PublicProductView`, cart/checkout/order/category/account views). The storefront is served at `/s/:slug/...` on the app host, or at `/...` on a customer's
  **custom domain** — `lib/storeHost.ts` (`onCustomDomain`, `storePath(slug, sub)`) hides that difference; always build storefront links with `storePath`.
- **Block system**: a section type must be added in lock-step in: backend `allowedBlockTypes` (+ any per-type sanitizer), `types/store.ts`,
  `lib/blockFactory.ts` (labels / catalogue / defaults), `components/store/StoreRenderer.vue` (renders both the editor preview and the public page),
  and `components/store/SectionSettings.vue` (property panel). `StoreBuilderView.vue` is the editor (drag-drop, undo, draft/publish, per-page state).
  Product pages are built from a template (blocks of `kind=product` pages) rendered with product context (`lib/productCtx.ts`, `ProductMain.vue`).
- **Two i18n systems — don't mix them up** (`src/i18n/README.md`):
  1. *Admin UI*: strings are written in Vietnamese in the source; `scripts/extract-ui-strings.mjs` scans `.vue`/`.ts` **and Go `{"error": "..."}` messages** into a
     catalogue embedded in the backend (`handlers/uicatalog/*.json`, `go:embed`); `src/i18n/en.json` is the hand-written Vietnamese→English source of truth;
     `lib/uiI18n.ts` translates the DOM at runtime (exact-match only). Every new Vietnamese UI string / server error needs an English entry or `i18n:check`
     fails; user content is protected with `data-i18n="skip"`. Use `--missing` / `--merge` / `--prune` (assign by exact Vietnamese key, and re-run `--missing`
     right before `--merge` — numbering shifts if other files changed).
  2. *Public storefront*: built-in strings in `lib/i18n.ts` / `lib/i18nEn.ts`, owner content translated via AI (`lib/siteTranslate.ts`, `POST /sites/:id/translate`,
     auto-translated on publish), currency/market switching in `lib/markets.ts` (prices are always VND; conversion is display-only).
- **SEO for a client-rendered SPA**: `functions/_middleware.js` (Cloudflare Pages Function) asks `/storefront/public/seo` and injects title/OG/canonical/JSON-LD into
  the HTML for bots, sharing `src/lib/seoTags.ts` with the browser; `functions/sitemap.xml.js`, `robots.txt.js` and `functions/tikwm/` (proxy) live beside it.
  The function must fail open (any error returns the untouched HTML) and call `next()` once.

## Working-environment gotchas (Windows + VS Code)

- Git Bash tool collapses `\\` to `\`, which corrupts generated code with regexes/escapes — write scripts to a file (Write/Edit) instead of `node -e '...'`.
  A literal `"﻿"` in Go source gets turned into a real BOM; use `string(rune(0xFEFF))`.
- Go: `/c/Program Files/Go/bin`; Node: `/c/Program Files/nodejs`. Bash resets cwd between calls — use absolute paths.
- **Other Claude sessions may be editing the same working tree.** Run `git status` first, keep edits to shared files small and re-read before editing, and
  never `git commit` without limiting it to your own paths (`git commit --only` / reset the index first). A red build/`i18n:check` caused by files you didn't touch isn't yours to fix.
