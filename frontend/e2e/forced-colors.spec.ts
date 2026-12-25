import { writeFile } from 'node:fs/promises';
import { expect, request as createRequest, test, type Locator, type Page } from '@playwright/test';

async function tabTo(page: Page, target: Locator) {
  for (let step = 0; step < 80; step++) {
    if (await target.evaluate((element) => element === document.activeElement)) break;
    await page.keyboard.press('Tab');
  }
  await expect(target).toBeFocused();
}

const focusEvidence = (target: Locator) =>
  target.evaluate((element) => {
    const style = getComputedStyle(element);
    return {
      visible: element.matches(':focus-visible'),
      outline: style.outlineStyle,
      width: parseFloat(style.outlineWidth),
      color: style.outlineColor,
      background: style.backgroundColor,
      shadow: style.boxShadow,
    };
  });

for (const theme of ['light', 'dark'] as const) {
  test(`keyboard focus and selected editor tabs stay visible in forced colors (${theme})`, async ({
    page,
    request,
  }, testInfo) => {
    await page.emulateMedia({ forcedColors: 'active', colorScheme: theme });
    await page.goto('/login');
    const enter = page.getByRole('button', { name: 'Entrar', exact: true });
    await expect(enter).toBeVisible();
    await tabTo(page, enter);
    const loginFocus = await focusEvidence(enter);
    await writeFile(testInfo.outputPath('login-focus.json'), JSON.stringify(loginFocus, null, 2));
    await page.screenshot({ path: testInfo.outputPath('login.png') });
    expect.soft(loginFocus.visible).toBe(true);
    expect.soft(loginFocus.outline).not.toBe('none');
    expect.soft(loginFocus.width).toBeGreaterThanOrEqual(2);

    const api = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
    const login = await request.post(`${api}/api/v1/auth/login`, {
      data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
    });
    expect(login.ok()).toBe(true);
    const { token } = (await login.json()).data;
    const headers = { Authorization: `Bearer ${token}` };
    try {
      const widgets = (await (await request.get(`${api}/api/v1/widgets`, { headers })).json()).data;
      const widget = widgets.find((item: { kind: string }) => item.kind === 'model') ?? widgets[0];
      expect(widget).toBeTruthy();
      const before = (
        await (await request.get(`${api}/api/v1/widgets/${widget.ulid}`, { headers })).json()
      ).data.spec;
      await page.addInitScript((value) => sessionStorage.setItem('md.session.token', value), token);
      await page.goto(`/widgets/${widget.ulid}/edit`);
      const tabs = page
        .getByRole('complementary', { name: 'Configurar análise' })
        .getByRole('tablist');
      await expect(tabs).toBeVisible();
      const data = tabs.getByRole('tab', { name: 'Dados', exact: true });
      const visual = tabs.getByRole('tab', { name: 'Visual', exact: true });
      await tabTo(page, tabs.getByRole('tab', { selected: true }));
      await page.keyboard.press('Home');
      await expect(data).toBeFocused();
      await page.keyboard.press('ArrowRight');
      await expect(visual).toBeFocused();
      await expect(visual).toHaveAttribute('aria-selected', 'true');
      const editorFocus = await focusEvidence(visual);
      const selected = await visual.evaluate(
        (element) => getComputedStyle(element).textDecorationLine,
      );
      await writeFile(
        testInfo.outputPath('editor-focus.json'),
        JSON.stringify({ editorFocus, selected }, null, 2),
      );
      await page.screenshot({ path: testInfo.outputPath('editor.png') });
      expect.soft(editorFocus.outline).not.toBe('none');
      expect.soft(editorFocus.width).toBeGreaterThanOrEqual(2);
      expect.soft(selected).toContain('underline');
      await page.keyboard.press('Tab');
      await expect(visual).not.toBeFocused();
      await page.screenshot({ path: testInfo.outputPath('selected-without-focus.png') });
      expect(
        await visual.evaluate((element) => getComputedStyle(element).textDecorationLine),
      ).toContain('underline');
      const compact = page.getByRole('switch', { name: /Números compactos/ });
      await expect(compact).toBeVisible();
      const thumb = compact.locator('[data-switch-thumb]');
      const thumbBefore = await thumb.evaluate((element) => {
        const style = getComputedStyle(element);
        return {
          border: style.borderStyle,
          width: parseFloat(style.borderWidth),
          color: style.borderColor,
          background: style.backgroundColor,
          x: element.getBoundingClientRect().x,
        };
      });
      expect(thumbBefore.border).toBe('solid');
      expect(thumbBefore.width).toBeGreaterThanOrEqual(1);
      await tabTo(page, compact);
      const initial = await compact.getAttribute('aria-checked');
      await page.keyboard.press('Space');
      await expect(compact).toHaveAttribute('aria-checked', initial === 'true' ? 'false' : 'true');
      await expect
        .poll(() => thumb.evaluate((element) => element.getBoundingClientRect().x))
        .not.toBe(thumbBefore.x);
      await writeFile(testInfo.outputPath('switch.json'), JSON.stringify(thumbBefore, null, 2));
      await page.screenshot({ path: testInfo.outputPath('switch-toggled.png') });
      // Return the unsaved preference to its original value; do not persist edits.
      await page.keyboard.press('Space');
      await expect(compact).toHaveAttribute('aria-checked', initial!);
      await page.emulateMedia({ forcedColors: 'none' });
      expect(
        await visual.evaluate((element) => getComputedStyle(element).textDecorationLine),
      ).not.toContain('underline');
      expect(
        await thumb.evaluate((element) => parseFloat(getComputedStyle(element).borderWidth)),
      ).toBe(0);
      const after = (
        await (await request.get(`${api}/api/v1/widgets/${widget.ulid}`, { headers })).json()
      ).data.spec;
      expect(after).toEqual(before);
    } finally {
      const cleanup = await createRequest.newContext();
      try {
        expect((await cleanup.post(`${api}/api/v1/auth/logout`, { headers })).ok()).toBe(true);
      } finally {
        await cleanup.dispose();
      }
    }
  });
}

test('embedded and public expanded readers retain selected tabs after focus moves', async ({
  page,
  request,
}, testInfo) => {
  const api = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:18773';
  const login = await request.post(`${api}/api/v1/auth/login`, {
    data: { email: 'monitor-owner@example.test', password: 'local-monitoring-demo' },
  });
  expect(login.ok()).toBe(true);
  const headers = { Authorization: `Bearer ${(await login.json()).data.token}` };
  let dashboard: string | undefined;
  try {
    const list = (await (await request.get(`${api}/api/v1/dashboards`, { headers })).json()).data;
    const source = (
      await (await request.get(`${api}/api/v1/dashboards/${list[0].ulid}`, { headers })).json()
    ).data;
    const created = await request.post(`${api}/api/v1/dashboards`, {
      headers,
      data: { name: 'Cores forçadas · revisão temporária' },
    });
    expect(created.status()).toBe(201);
    dashboard = (await created.json()).data.ulid;
    expect(
      (
        await request.patch(`${api}/api/v1/dashboards/${dashboard}`, {
          headers,
          data: { layout: source.layout, filters: source.filters },
        })
      ).ok(),
    ).toBe(true);
    expect(
      (
        await request.post(`${api}/api/v1/dashboards/${dashboard}/publish`, { headers, data: {} })
      ).ok(),
    ).toBe(true);
    await page.emulateMedia({ forcedColors: 'active', colorScheme: 'dark' });
    await page.setViewportSize({ width: 390, height: 844 });
    for (const channel of ['embed', 'public'] as const) {
      const minted = await request.post(
        `${api}/api/v1/dashboards/${dashboard}/${channel === 'embed' ? 'embed-token' : 'public-link'}`,
        { headers, data: channel === 'embed' ? { ttl: 300 } : {} },
      );
      expect(minted.ok()).toBe(true);
      const token = (await minted.json()).data.token;
      if (channel === 'embed') {
        await page.goto(`/embed-demo.html?dash=${dashboard}&token=${encodeURIComponent(token)}`);
        await page.locator('select[name="locale"]').selectOption('pt-BR');
        await page.getByRole('button', { name: 'Mount', exact: true }).click();
      } else await page.goto(`/p/${token}?lang=pt-BR`);
      const root =
        channel === 'embed' ? page.frameLocator('iframe[title="mad-dash dashboard"]') : page;
      const expand = root
        .locator('.ecell')
        .getByRole('button', { name: 'Expandir', exact: true })
        .first();
      await expect(expand).toBeVisible();
      await expand.focus();
      await page.keyboard.press('Enter');
      const dialog = root.getByRole('dialog');
      const visual = dialog.getByRole('tab', { name: 'Visualização', exact: true });
      const data = dialog.getByRole('tab', { name: 'Dados', exact: true });
      await expect(dialog.getByRole('button', { name: 'Fechar', exact: true })).toBeFocused();
      // The data tab only exists once the result has loaded.
      await expect(data).toBeVisible();
      await visual.focus();
      await expect(visual).toBeFocused();
      await page.keyboard.press('ArrowRight');
      await expect(data).toBeFocused();
      await expect(data).toHaveAttribute('aria-selected', 'true');
      await expect(dialog.getByRole('table')).toBeVisible();
      await page.keyboard.press('Tab');
      await expect(data).not.toBeFocused();
      const evidence = await data.evaluate((element) => ({
        selected: element.getAttribute('aria-selected'),
        decoration: getComputedStyle(element).textDecorationLine,
      }));
      expect(evidence.decoration).toContain('underline');
      await writeFile(testInfo.outputPath(`${channel}.json`), JSON.stringify(evidence, null, 2));
      await dialog.screenshot({ path: testInfo.outputPath(`${channel}-reader.png`) });
      await page.keyboard.press('Escape');
      await expect(dialog).toHaveCount(0);
      await expect(expand).toBeFocused();
    }
  } finally {
    const cleanup = await createRequest.newContext();
    try {
      if (dashboard) {
        await cleanup.delete(`${api}/api/v1/dashboards/${dashboard}/public-link`, { headers });
        expect(
          (await cleanup.delete(`${api}/api/v1/dashboards/${dashboard}`, { headers })).ok(),
        ).toBe(true);
      }
      expect((await cleanup.post(`${api}/api/v1/auth/logout`, { headers })).ok()).toBe(true);
    } finally {
      await cleanup.dispose();
    }
  }
});
