// Phone-width dashboard reading — the flow that made this work necessary:
// an executive opens a dashboard on a phone. Everything asserted here is
// produced by the SHARED resolver (src/shared/layout/responsive), so a
// regression in it breaks this spec before it reaches a viewer.
//
// The viewport is declared per-file rather than as a Playwright project so
// the rest of the suite keeps its desktop assumptions untouched.
import { expect, test } from '@playwright/test';
import { injectDemoSession, useEnglishLocale } from './helpers';

const PHONE = { width: 390, height: 844 };
const TABLET = { width: 768, height: 1024 };
const DESKTOP = { width: 1440, height: 900 };

test.use({ viewport: PHONE });

test.beforeEach(async ({ page, request }) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
});

async function openSalesDemo(page: import('@playwright/test').Page) {
  await page.goto('/dashboards');
  await page
    .getByRole('link', { name: /Sales Demo/ })
    .first()
    .click();
  await expect(page).toHaveURL(/\/dashboards\/[a-z0-9]{26}$/);
  await expect(page.getByText('Revenue by month')).toBeVisible({ timeout: 20_000 });
}

/** Left edge and width of every rendered grid cell, top to bottom. */
async function cellBoxes(page: import('@playwright/test').Page) {
  const cells = page.locator('[data-testid="dashboard-canvas"] [data-layout-key]');
  // Read all cards in the same browser frame. Sequential boundingBox calls can
  // straddle a filter/header reflow and compare coordinates from different layouts.
  const boxes = await cells.evaluateAll((elements) =>
    elements.map((element) => {
      const { x, y, width, height } = element.getBoundingClientRect();
      return { x, y, width, height };
    }),
  );
  return boxes.sort((a, b) => a.y - b.y || a.x - b.x);
}

test('a dashboard stacks into one readable column on a phone', async ({ page }) => {
  await openSalesDemo(page);

  const canvas = page.getByTestId('dashboard-canvas');
  await expect(canvas).toHaveAttribute('data-breakpoint', 'sm');

  const boxes = await cellBoxes(page);
  expect(boxes.length).toBeGreaterThan(1);

  // One column: every card starts at the same left edge and is the same width.
  const [first] = boxes;
  for (const box of boxes) {
    expect(Math.abs(box.x - first.x)).toBeLessThan(2);
    expect(Math.abs(box.width - first.width)).toBeLessThan(2);
  }

  // …and they stack, never sit side by side.
  for (let i = 1; i < boxes.length; i += 1) {
    expect(boxes[i].y).toBeGreaterThanOrEqual(boxes[i - 1].y + boxes[i - 1].height - 2);
  }

  // Minimum height floor: nothing collapses to an illegible sliver.
  for (const box of boxes) expect(box.height).toBeGreaterThanOrEqual(60);

  // Nothing may overflow the viewport horizontally.
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow).toBeLessThanOrEqual(1);
});

test('the sidebar is a drawer and the filter bar a sheet on a phone', async ({ page }) => {
  await openSalesDemo(page);

  // The rail is gone; the hamburger opens the same navigation as a dialog.
  await expect(page.getByRole('link', { name: 'Models', exact: true })).toBeHidden();
  await page.getByRole('button', { name: 'Open menu' }).click();
  const drawer = page.getByRole('dialog');
  await expect(drawer).toBeVisible();
  await expect(drawer.getByRole('link', { name: 'Models', exact: true })).toBeHidden();
  await drawer.locator('summary').filter({ hasText: 'Data' }).click();
  await expect(drawer.getByRole('link', { name: 'Models', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(drawer).toBeHidden();

  // Filters collapse behind a summary row that opens a bottom sheet.
  const filterTrigger = page.getByRole('button', { name: /^Filters/ });
  await expect(filterTrigger).toBeVisible();
  await filterTrigger.click();
  const sheet = page.getByRole('dialog');
  await expect(sheet).toBeVisible();
  await expect(sheet.getByLabel('Country')).toBeVisible();

  await sheet.getByLabel('Country').selectOption('BR');
  await sheet.getByRole('button', { name: 'Done' }).click();
  await expect(sheet).toBeHidden();

  // …and the summary now says how many filters are active.
  await expect(page.getByText('1 active filter')).toBeVisible();
});

test('the editor previews a phone without persisting the reflow', async ({ page }) => {
  // The failure mode this guards: an author checks the phone preview and the
  // editor autosaves the stacked geometry as THE dashboard, destroying the
  // desktop layout for everyone.
  await page.setViewportSize(DESKTOP);

  const writes: string[] = [];
  page.on('request', (request) => {
    if (request.method() === 'PATCH' && /\/api\/v1\/dashboards\//.test(request.url())) {
      writes.push(request.postData() ?? '');
    }
  });

  await page.goto('/dashboards');
  await page
    .getByRole('link', { name: /Sales Demo/ })
    .first()
    .click();
  await page.getByRole('link', { name: 'Edit' }).click();
  await expect(page).toHaveURL(/\/edit$/);
  await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'lg');

  await page.getByRole('button', { name: 'Phone' }).click();
  const frame = page.getByTestId('viewport-preview-frame');
  await expect(frame).toBeVisible();
  await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'sm');
  // Autosave is debounced at 700ms — give it more than a chance to fire.
  await page.waitForTimeout(2000);

  // Nothing that was saved may carry a one-column geometry.
  for (const body of writes) expect(body).not.toContain('"w":1,');

  await page.getByRole('button', { name: 'Desktop' }).click();
  await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'lg');
});

test('a tablet gets two columns and a desktop the authored twelve', async ({ page }) => {
  await page.setViewportSize(TABLET);
  await openSalesDemo(page);

  const canvas = page.getByTestId('dashboard-canvas');
  await expect(canvas).toHaveAttribute('data-breakpoint', 'md');

  const tabletBoxes = await cellBoxes(page);
  // At two columns at least one pair shares a row.
  const sharesRow = tabletBoxes.some((box, i) =>
    tabletBoxes.some((other, j) => i !== j && Math.abs(other.y - box.y) < 2 && other.x !== box.x),
  );
  expect(sharesRow).toBe(true);

  await page.setViewportSize(DESKTOP);
  await expect(canvas).toHaveAttribute('data-breakpoint', 'lg');
});

/**
 * A page that overflows the viewport is BROKEN, not "desktop-first". These
 * three did — /connections by 214px (a card grew to its min-content width
 * because the file-path line is `truncate`, i.e. nowrap), the widget builder
 * by 206px (a fixed 264+340px three-pane grid with no responsive prefixes) and
 * /linhas-do-tempo by 81px (a row of five action buttons that refused to
 * wrap). What is asserted is the only thing that matters to a reader: no axis
 * of the page scrolls sideways, and the studio's own scroll container is not
 * hiding the overflow either.
 */
const NO_SIDEWAYS_SCROLL = [
  { name: 'connections', path: '/connections' },
  { name: 'timelines', path: '/linhas-do-tempo' },
  { name: 'widget builder', path: '/widgets/new' },
  { name: 'model builder', path: '/widgets/new/model' },
  { name: 'pivot builder', path: '/widgets/new/pivot' },
];

for (const { name, path } of NO_SIDEWAYS_SCROLL) {
  test(`${name} fits a phone viewport`, async ({ page }) => {
    await page.goto(path);
    // Every one of these renders a heading immediately; waiting on the network
    // being idle would hang on the studio's polling queries.
    await expect(page.locator('h1, header').first()).toBeVisible({ timeout: 20_000 });
    await page.waitForTimeout(1500);

    const overflow = await page.evaluate(() => {
      const root = document.documentElement;
      const document_ = root.scrollWidth - root.clientWidth;

      // …and the same question for every element that is NOT allowed to clip
      // or scroll horizontally. `overflow-x: hidden` is deliberate truncation
      // (`.truncate`), `auto`/`scroll` is a designed scroller (Monaco, a wide
      // table); anything else that overflows is a layout that does not fit.
      let worst = 0;
      let culprit = '';
      for (const element of document.querySelectorAll<HTMLElement>('body, body *')) {
        const over = element.scrollWidth - element.clientWidth;
        if (over <= 1 || element.clientWidth === 0) continue;
        const overflowX = getComputedStyle(element).overflowX;
        if (overflowX === 'hidden' || overflowX === 'auto' || overflowX === 'scroll') continue;
        if (over > worst) {
          worst = over;
          culprit = element.tagName.toLowerCase() + '.' + String(element.className).slice(0, 80);
        }
      }
      return { document: document_, worst, culprit };
    });

    expect(overflow.document, `${name}: the document scrolls sideways`).toBeLessThanOrEqual(1);
    expect(overflow.worst, `${name}: ${overflow.culprit} overflows`).toBeLessThanOrEqual(1);
  });
}

/**
 * Hover is what reveals a cell's action toolbar; a touch device has none, so
 * the strip is permanently visible — and six 44px targets used to sit on top
 * of the card title (4 of the 7 demo cells). On touch it collapses into ONE
 * overflow menu instead. `isMobile` is what makes `(hover: none)` match.
 */
test.describe('touch', () => {
  test.use({ hasTouch: true, isMobile: true });

  test('a widget cell parks ONE action button on touch, clear of the title', async ({ page }) => {
    await page.goto('/dashboards');
    await page.locator('a[href^="/dashboards/"]').first().click();
    await expect(page.locator('[data-widget]').first()).toBeVisible({ timeout: 20_000 });
    await expect(page.locator('.wcell-actions').first()).toBeVisible();
    await page.waitForTimeout(3000);

    expect(await page.evaluate(() => matchMedia('(hover: none)').matches)).toBe(true);

    const covered = await page.evaluate(() => {
      let cells = 0;
      let overlapping = 0;
      let widest = 0;
      for (const cell of document.querySelectorAll('[data-widget]')) {
        const bar = cell.querySelector('.wcell-actions');
        if (!bar) continue;
        cells += 1;
        const barBox = bar.getBoundingClientRect();
        widest = Math.max(widest, Math.round(barBox.width));

        // Overlap against RENDERED TEXT, not containers: a full-width flex row
        // whose words all sit on the left is not covered by a right-hand
        // corner, and asserting on bounding boxes would call that a failure.
        const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
        let node: Node | null;
        while ((node = walker.nextNode())) {
          if (bar.contains(node.parentElement)) continue;
          if (!node.nodeValue?.trim()) continue;
          const range = document.createRange();
          range.selectNodeContents(node);
          let hit = false;
          for (const rect of range.getClientRects()) {
            const x = Math.min(barBox.right, rect.right) - Math.max(barBox.left, rect.left);
            const y = Math.min(barBox.bottom, rect.bottom) - Math.max(barBox.top, rect.top);
            if (x > 1 && y > 1) hit = true;
          }
          if (hit) {
            overlapping += 1;
            break;
          }
        }
      }
      return { cells, overlapping, widest };
    });

    expect(covered.cells).toBeGreaterThan(0);
    expect(covered.overlapping, 'the toolbar covers card text on touch').toBe(0);
    // One 44px target plus its chrome — not a six-button strip.
    expect(covered.widest).toBeLessThanOrEqual(110);

    // …and the actions are still reachable, with a word next to each glyph.
    await page
      .locator('.wcell-actions')
      .first()
      .getByRole('button', { name: 'More actions' })
      .click();
    await expect(page.getByRole('menuitem', { name: 'Refresh' })).toBeVisible();
  });
});
