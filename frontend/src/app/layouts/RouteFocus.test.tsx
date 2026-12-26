import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { Link, MemoryRouter, Navigate, useLocation, useNavigate } from 'react-router';
import { describe, expect, it, vi } from 'vitest';
import { RouteFocus } from './RouteFocus';

function Fixture({ autofocus = false }: { autofocus?: boolean }) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const [menu, setMenu] = useState(false);
  return (
    <>
      <RouteFocus />
      {pathname === '/old' && <Navigate to="/home" replace />}
      <nav>
        <Link to="/next">Next</Link>
        <Link to="?filter=paid">Filter</Link>
        <Link to="/old">Old address</Link>
        <button onClick={() => void navigate(-1)}>Back</button>
        <button
          onClick={() => {
            setMenu(true);
            void navigate('/next');
          }}
        >
          Menu navigation
        </button>
      </nav>
      {menu && (
        <div role="menu">
          <button onClick={() => setMenu(false)}>Close menu</button>
        </div>
      )}
      <main
        id="main-content"
        tabIndex={-1}
        ref={(main) => {
          if (main) main.scrollTo = vi.fn();
        }}
      >
        <h1>{pathname}</h1>
        {autofocus && pathname === '/next' ? <input aria-label="Destination" autoFocus /> : null}
        <button>Content action</button>
      </main>
    </>
  );
}

function setup(autofocus = false, opened = '/home') {
  render(
    <MemoryRouter initialEntries={[opened]}>
      <Fixture autofocus={autofocus} />
    </MemoryRouter>,
  );
  return userEvent.setup();
}

async function nextFrame() {
  await act(() => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())));
}

describe('RouteFocus', () => {
  it('preserves initial tab order and focuses content on forward and back navigation', async () => {
    const user = setup();
    await user.tab();
    expect(screen.getByRole('link', { name: 'Next' })).toHaveFocus();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
    await user.tab();
    expect(screen.getByRole('button', { name: 'Content action' })).toHaveFocus();
    await user.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
  });

  it('leaves the focus alone when the address that was opened led to another one', async () => {
    const user = setup(false, '/old');
    await nextFrame();
    expect(screen.getByRole('heading', { name: '/home' })).toBeInTheDocument();
    expect(document.body).toHaveFocus();
    await user.click(screen.getByRole('link', { name: 'Next' }));
    await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
    await user.click(screen.getByRole('link', { name: 'Old address' }));
    expect(await screen.findByRole('heading', { name: '/home' })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
  });

  it('does not move focus for query-only changes or steal destination autofocus', async () => {
    const user = setup(true);
    await user.click(screen.getByRole('link', { name: 'Filter' }));
    await nextFrame();
    expect(screen.getByRole('link', { name: 'Filter' })).toHaveFocus();
    await user.click(screen.getByRole('link', { name: 'Next' }));
    await nextFrame();
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Destination' })).toHaveFocus());
  });

  it('waits for closing navigation overlays without pulling focus out of them', async () => {
    const user = setup();
    await user.click(screen.getByRole('button', { name: 'Menu navigation' }));
    expect(screen.getByRole('main')).not.toHaveFocus();
    // Programmatic close models the end of an exit animation, without new user input.
    act(() => screen.getByRole('button', { name: 'Close menu' }).click());
    await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
  });

  it('takes focus back once when a closed overlay returns it to its trigger afterwards', async () => {
    const user = setup();
    const trigger = screen.getByRole('button', { name: 'Menu navigation' });
    await user.click(trigger);
    act(() => screen.getByRole('button', { name: 'Close menu' }).click());
    await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
    // Radix returns focus from a timer, which may run after our frame.
    act(() => trigger.focus());
    expect(screen.getByRole('main')).toHaveFocus();
    // Anything after that return is deliberate, e.g. a screen reader moving focus.
    act(() => trigger.focus());
    await nextFrame();
    expect(trigger).toHaveFocus();
  });

  it('does not hold focus when the overlay already returned it, or none was open', async () => {
    const user = setup();
    const trigger = screen.getByRole('button', { name: 'Menu navigation' });
    await user.click(trigger);
    act(() => {
      const close = screen.getByRole('button', { name: 'Close menu' });
      close.focus(); // an open overlay holds focus
      close.click();
    });
    act(() => trigger.focus());
    await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
    act(() => trigger.focus());
    await nextFrame();
    expect(trigger).toHaveFocus();

    await user.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
    act(() => trigger.focus());
    await nextFrame();
    expect(trigger).toHaveFocus();
  });

  it('cancels pending focus when the person starts a new keyboard action', async () => {
    const user = setup();
    await user.click(screen.getByRole('button', { name: 'Menu navigation' }));
    const filter = screen.getByRole('link', { name: 'Filter' });
    filter.focus();
    await user.keyboard('x');
    const close = screen.getByRole('button', { name: 'Close menu' });
    act(() => close.click());
    await waitFor(() => expect(screen.queryByRole('menu')).not.toBeInTheDocument());
    await nextFrame();
    expect(filter).toHaveFocus();
  });
});
