import { render, screen } from '@testing-library/react';
import { Database } from 'lucide-react';
import { describe, expect, it } from 'vitest';
import { EmptyState } from './empty-state';

describe('EmptyState', () => {
  it('renders title, description and action', () => {
    render(
      <EmptyState
        icon={Database}
        title="No connections"
        description="Connect a database to get started."
        action={<button type="button">Connect</button>}
      />,
    );

    expect(screen.getByText('No connections')).toBeInTheDocument();
    expect(screen.getByText('Connect a database to get started.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Connect' })).toBeInTheDocument();
  });

  it('renders without optional parts', () => {
    render(<EmptyState title="Empty" />);
    expect(screen.getByText('Empty')).toBeInTheDocument();
  });

  it('teaches: a hint saying what the missing thing IS, next to the way to make one', () => {
    render(
      <EmptyState
        title="Nenhum modelo ainda"
        description="Modele seus dados uma vez."
        hint="Um modelo descreve tabelas, junções, campos e métricas oficiais."
        action={<button type="button">Novo modelo</button>}
        secondaryAction={<button type="button">Ver exemplo</button>}
      />,
    );

    expect(screen.getByText(/Um modelo descreve tabelas/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Novo modelo' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Ver exemplo' })).toBeInTheDocument();
  });

  it('keeps the secondary action available even without a primary one', () => {
    render(<EmptyState title="Nada aqui" secondaryAction={<button type="button">Voltar</button>} />);
    expect(screen.getByRole('button', { name: 'Voltar' })).toBeInTheDocument();
  });

  it('omits the action row entirely when there is nothing to offer', () => {
    const { container } = render(<EmptyState title="Nada aqui" hint="Só uma explicação." />);
    expect(container.querySelectorAll('button')).toHaveLength(0);
    expect(screen.getByText('Só uma explicação.')).toBeInTheDocument();
  });
});
