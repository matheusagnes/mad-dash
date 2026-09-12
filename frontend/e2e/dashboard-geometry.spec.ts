import { expect, test } from '@playwright/test';
import { demoToken, injectDemoSession, useEnglishLocale } from './helpers';

// Exercise touch action menus as well as keyboard operation in this context.
test.use({ hasTouch: true });

test('positions and sizes cards by keyboard without compacting or saving the phone reflow', async ({
  page,
  request,
}, testInfo) => {
  await useEnglishLocale(page);
  await injectDemoSession(page, request);
  const headers = { Authorization: `Bearer ${await demoToken(request)}` };
  const widgets = (await (await request.get('/api/v1/widgets', { headers })).json()).data;
  const widget = widgets.find((entry: { name: string }) => entry.name === 'Revenue by month');
  const created = await request.post('/api/v1/dashboards', {
    headers,
    data: { name: `Keyboard layout ${Date.now()}` },
  });
  expect(created.status()).toBe(201);
  const id = (await created.json()).data.ulid;
  const path = `/api/v1/dashboards/${id}`;
  const layout = {
    tabs: [
      { id: 'summary', title: 'Summary' },
      { id: 'details', title: 'Details' },
    ],
    items: [
      {
        kind: 'text',
        id: 'note',
        text: 'A note with preserved content',
        variant: 'text',
        x: 0,
        y: 0,
        w: 6,
        h: 2,
        tabId: 'summary',
      },
      { widget: widget.ulid, x: 6, y: 0, w: 6, h: 4, tabId: 'summary', style: { hideTitle: true } },
      {
        kind: 'text',
        id: 'other',
        text: 'Other tab stays unchanged',
        variant: 'text',
        x: 0,
        y: 6,
        w: 12,
        h: 4,
        tabId: 'details',
      },
    ],
  };
  expect((await request.patch(path, { headers, data: { layout } })).ok()).toBe(true);
  const read = async () =>
    (await (await request.get(`${path}?mode=draft`, { headers })).json()).data.layout;
  const original = await read();
  const note = () => page.locator('[data-layout-key="text:note"]');
  const chart = () => page.locator(`[data-layout-key="${widget.ulid}"]`);
  const dialog = () => page.getByRole('dialog', { name: 'Position and size', exact: true });
  const noteGeometry = async () =>
    (await read()).items.find((item: { id?: string }) => item.id === 'note');
  const yInCanvas = async () => {
    const card = await note().boundingBox();
    const canvas = await page.getByTestId('dashboard-canvas').boundingBox();
    return Math.round(card!.y - canvas!.y);
  };
  try {
    await page.setViewportSize({ width: 1600, height: 1000 });
    await page.goto(`/dashboards/${id}/edit`);
    await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'lg');
    await expect(page.getByText('Draft saved', { exact: true })).toBeVisible();
    // Dragging onto an occupied card does not move either card out of the way.
    const a = (await note().boundingBox())!;
    const b = (await chart().boundingBox())!;
    await page.mouse.move(a.x + 40, a.y + 65);
    await page.mouse.down();
    await page.mouse.move(b.x + 40, b.y + 65, { steps: 10 });
    await page.mouse.up();
    await expect.poll(yInCanvas).toBe(0);
    await expect(page.getByText('Draft saved', { exact: true })).toBeVisible();
    expect(await read()).toEqual(original);

    await note().getByRole('button', { name: 'Position and size', exact: true }).focus();
    await page.keyboard.press('Enter');
    await expect(dialog()).toBeVisible();
    await dialog().getByLabel('Starting row', { exact: true }).fill('7');
    await dialog().getByLabel('Height in rows', { exact: true }).fill('3');
    expect(await read()).toEqual(original); // local review is not an autosave
    await dialog().screenshot({
      path: testInfo.outputPath('geometry-desktop.png'),
      animations: 'disabled',
    });
    await dialog().getByRole('button', { name: 'Apply to draft' }).focus();
    await page.keyboard.press('Enter');
    await expect(dialog()).toHaveCount(0);
    await expect(note()).toBeFocused();
    await expect.poll(yInCanvas).toBe(6 * 84);
    await expect
      .poll(noteGeometry)
      .toMatchObject({ y: 6, h: 3, w: 6, text: 'A note with preserved content' });
    expect((await read()).items[1]).toEqual(original.items[1]);
    expect((await read()).items[2]).toEqual(original.items[2]);

    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'sm');
    expect(await page.evaluate(() => matchMedia('(hover: none)').matches)).toBe(true);
    await note().getByRole('button', { name: 'Position and size', exact: true }).click();
    await expect(dialog().getByLabel('Starting row', { exact: true })).toHaveValue('7');
    await dialog().getByRole('button', { name: 'Full width', exact: true }).click();
    await dialog().screenshot({
      path: testInfo.outputPath('geometry-mobile.png'),
      animations: 'disabled',
    });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await dialog().getByRole('button', { name: 'Apply to draft' }).click();
    await expect.poll(noteGeometry).toMatchObject({ x: 0, y: 6, w: 12, h: 3 });

    await chart().getByRole('button', { name: 'More actions', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Position and size', exact: true }).click();
    await dialog().getByLabel('Starting column', { exact: true }).fill('1');
    await dialog().getByLabel('Starting row', { exact: true }).fill('7');
    await dialog().getByRole('button', { name: 'Apply to draft' }).click();
    await expect(dialog().getByRole('alert')).toContainText('overlaps another card');
    await expect(dialog().getByRole('alert')).toBeFocused();
    expect((await read()).items[1]).toEqual(original.items[1]);
    await dialog().getByRole('button', { name: 'Place at the bottom' }).click();
    await dialog().getByRole('button', { name: 'Apply to draft' }).click();
    await expect
      .poll(async () => (await read()).items[1])
      .toEqual({ ...original.items[1], x: 0, y: 9 });
    await page.getByRole('main').evaluate((element) => element.scrollTo(0, 0));
    await page.getByRole('button', { name: 'Done', exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/dashboards/${id}$`));
    const final = await read();
    expect((await request.post(`${path}/publish`, { headers, data: {} })).ok()).toBe(true);
    await page.setViewportSize({ width: 1600, height: 1000 });
    await page.reload();
    await expect(page.getByTestId('dashboard-canvas')).toHaveAttribute('data-breakpoint', 'lg');
    await expect.poll(yInCanvas).toBe(6 * 84);
    await expect(page.getByRole('button', { name: 'Position and size', exact: true })).toHaveCount(
      0,
    );
    expect(await read()).toEqual(final);
  } finally {
    await request.delete(path, { headers });
  }
});
