## What & why

<!-- What does this PR change, and what problem does it solve? Link issues: Fixes #123 -->

## How

<!-- Anything a reviewer should know about the approach; call out tradeoffs. -->

## Checklist

- [ ] Tests added/updated for behavior changes (PHPUnit / Vitest / e2e)
- [ ] `php artisan test` and `./vendor/bin/pint --test` pass (backend changes)
- [ ] `npm run typecheck && npm run lint && npm test && npm run build` pass (frontend changes)
- [ ] i18n: new UI strings exist in **all three** of `pt-BR.json`, `en.json` and `es.json`
- [ ] `src/shared/` / `src/embed/` remain Tailwind-free and import nothing from `features/`/`app/`
- [ ] New error codes added to `ErrorCodes` + doc regenerated (`php artisan mad-dash:error-codes`)
- [ ] No breaking change to routes, response envelope, widget spec, or embed protocol — or it was discussed in an issue first

## Screenshots

<!-- For UI changes: before/after. -->
