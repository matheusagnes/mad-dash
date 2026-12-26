import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { CachePolicyForm } from '../components/CachePolicyForm';
import type { CachePolicy } from '../types';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('says for how long the cost of a query keeps it', async () => {
  const user = userEvent.setup();
  const policy: CachePolicy = {
    mode: 'adaptive',
    ttlS: 0,
    times: 60,
    schedule: null,
    source: 'organization',
  };
  const onSave = vi.fn();
  render(<CachePolicyForm policy={policy} effective={policy} onSave={onSave} />);

  expect(screen.getByText(/10 segundos fica guardada por 10 minutos/)).toBeInTheDocument();
  const times = screen.getByLabelText('Quantas vezes o que demorou');
  await user.clear(times);
  await user.type(times, '6');
  expect(screen.getByText(/guardada por 1 minuto\./)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  expect(onSave).toHaveBeenCalledWith({ policy: { mode: 'adaptive', times: 6 } });
});
