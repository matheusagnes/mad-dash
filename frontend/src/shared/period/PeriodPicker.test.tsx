import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createInstance } from 'i18next';
import { I18nextProvider, initReactI18next } from 'react-i18next';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PeriodPicker } from './PeriodPicker';
import { addPeriodTexts } from './texts';

const i18n = createInstance();
void i18n.use(initReactI18next).init({ lng: 'en', resources: {}, defaultNS: 'period' });
addPeriodTexts(i18n);

function setup(props: Partial<React.ComponentProps<typeof PeriodPicker>> = {}) {
  const onChange = vi.fn();
  render(
    <I18nextProvider i18n={i18n}>
      <PeriodPicker label="When" value="" onChange={onChange} zone="UTC" {...props} />
      <button type="button">elsewhere</button>
    </I18nextProvider>,
  );
  return { onChange, user: userEvent.setup() };
}
const trigger = () => screen.getByRole('button', { name: /^When: / });
const result = () => screen.getByRole('status').textContent?.replace(/\s/g, ' ');

beforeEach(async () => {
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-03-31T12:00:00Z') });
  await i18n.changeLanguage('en');
});
afterEach(() => {
  vi.useRealTimers();
});

describe('PeriodPicker', () => {
  it('says the rule on the button and the days in its title', () => {
    setup({ value: 'last-30-days' });
    expect(trigger()).toHaveTextContent('Last 30 days');
    expect(trigger().title.replace(/\s/g, ' ')).toBe('Mar 1 – 30, 2026');
  });

  it('applies a shortcut at once, as a rule and not as dates', async () => {
    const { onChange, user } = setup();
    await user.click(trigger());
    await user.click(screen.getByRole('button', { name: 'Last month' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith('last-1-month');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(trigger()).toHaveFocus();
  });

  it('writes "last N", with the current period and counted from the past', async () => {
    const { onChange, user } = setup();
    await user.click(trigger());
    fireEvent.change(screen.getByLabelText('How many'), { target: { value: '3' } });
    await user.selectOptions(screen.getByLabelText('Unit'), 'month');
    expect(result()).toBe('Dates: Dec 1, 2025 – Feb 28, 2026');
    await user.click(screen.getByLabelText('Include the current period'));
    expect(result()).toBe('Dates: Jan 1 – Mar 31, 2026');
    fireEvent.change(screen.getByLabelText('How many ago'), { target: { value: '7' } });
    expect(result()).toBe('Dates: Jan 1 – Mar 24, 2026');
    await user.click(screen.getByRole('button', { name: 'Apply' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith('last-3-months-with-current-from-7-days-ago');
  });

  it('does not apply a number that is missing', async () => {
    const { user } = setup();
    await user.click(trigger());
    fireEvent.change(screen.getByLabelText('How many'), { target: { value: '' } });
    expect(screen.getByRole('button', { name: 'Apply' })).toBeDisabled();
    expect(result()).toBe('Choose a period.');
  });

  it('writes fixed dates, one end or both, and refuses them in the wrong order', async () => {
    const { onChange, user } = setup();
    await user.click(trigger());
    fireEvent.change(screen.getByLabelText('From'), { target: { value: '2026-02-10' } });
    expect(result()).toBe('Dates: Since Feb 10, 2026');
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-02-01' } });
    expect(screen.getByRole('button', { name: 'Apply' })).toBeDisabled();
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-02-20' } });
    await user.click(screen.getByRole('button', { name: 'Apply' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith('2026-02-10..2026-02-20');
  });

  it('starts the fixed dates from the days of the period that is chosen', async () => {
    const { onChange, user } = setup({ value: 'this-month' });
    await user.click(trigger());
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-03-15' } });
    await user.click(screen.getByRole('button', { name: 'Apply' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith('2026-03-01..2026-03-15');
  });

  it('clears', async () => {
    const { onChange, user } = setup({ value: 'today' });
    await user.click(trigger());
    await user.click(screen.getByRole('button', { name: 'Clear' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith('');
  });

  it('closes with Escape without closing what is around it, and with a click elsewhere', async () => {
    const { onChange, user } = setup();
    const around = vi.fn();
    document.addEventListener('keydown', around);
    await user.click(trigger());
    await user.keyboard('{Escape}');
    document.removeEventListener('keydown', around);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(around).not.toHaveBeenCalled();
    expect(trigger()).toHaveFocus();

    await user.click(trigger());
    await user.click(screen.getByRole('button', { name: 'elsewhere' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(onChange).not.toHaveBeenCalled();
  });

  it('offers only days where only one fits', async () => {
    const { onChange, user } = setup({ single: true });
    await user.click(trigger());
    const panel = within(screen.getByRole('dialog', { name: 'When' }));
    expect(panel.queryByRole('button', { name: 'Last month' })).not.toBeInTheDocument();
    fireEvent.change(panel.getByLabelText('How many ago'), { target: { value: '' } });
    expect(panel.getByRole('button', { name: 'Apply' })).toBeDisabled();
    fireEvent.change(panel.getByLabelText('How many ago'), { target: { value: '30' } });
    expect(result()).toBe('Dates: Mar 1, 2026');
    await user.click(panel.getByRole('button', { name: 'Apply' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith('today-from-30-days-ago');
  });

  it('speaks the three languages', async () => {
    setup({ value: 'last-3-months-with-current-from-1-year-ago' });
    await i18n.changeLanguage('pt-BR');
    expect(
      await screen.findByText('Últimos 3 meses, com o período atual, contando de 1 ano atrás'),
    ).toBeInTheDocument();
    await i18n.changeLanguage('es');
    expect(
      await screen.findByText('Últimos 3 meses, con el período actual, contando desde hace 1 año'),
    ).toBeInTheDocument();
  });
});
