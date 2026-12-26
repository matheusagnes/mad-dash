import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from './alert-dialog';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from './dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from './dropdown-menu';
import { Sheet, SheetContent, SheetDescription, SheetTitle } from './sheet';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const WINDOWS = {
  dialog: [Dialog, DialogContent, DialogTitle, DialogDescription],
  sheet: [Sheet, SheetContent, SheetTitle, SheetDescription],
  alert: [AlertDialog, AlertDialogContent, AlertDialogTitle, AlertDialogDescription],
} as const;

/** Opened by a state, as most of the studio is, and never by a trigger of its own. */
function Page({ kind }: { kind: keyof typeof WINDOWS }) {
  const [open, setOpen] = useState(false);
  const [isGone, setGone] = useState(false);
  const [Root, Content, Title, Description] = WINDOWS[kind];
  return (
    <main id="main-content" tabIndex={-1}>
      {!isGone && <button onClick={() => setOpen(true)}>Open</button>}
      <DropdownMenu>
        <DropdownMenuTrigger>More</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => setOpen(true)}>Open from the menu</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Root open={open} onOpenChange={setOpen}>
        <Content>
          <Title>Window</Title>
          <Description>What it is about</Description>
          <input aria-label="Name" autoFocus />
          <button onClick={() => setGone(true)}>Take the opener away</button>
        </Content>
      </Root>
    </main>
  );
}

const role = (kind: string) => (kind === 'alert' ? 'alertdialog' : 'dialog');

it.each(['dialog', 'sheet', 'alert'] as const)(
  'gives the focus back to the button that opened a %s',
  async (kind) => {
    const user = userEvent.setup();
    render(<Page kind={kind} />);
    // Twice: the second time counts as much as the first.
    for (let time = 0; time < 2; time++) {
      screen.getByRole('button', { name: 'Open' }).focus();
      await user.keyboard('{Enter}');
      await screen.findByRole(role(kind));
      await user.keyboard('{Escape}');
      await waitFor(() => expect(screen.getByRole('button', { name: 'Open' })).toHaveFocus());
    }
  },
);

it('gives it to the button of the menu when an item of the menu opened the window', async () => {
  const user = userEvent.setup();
  render(<Page kind="dialog" />);
  screen.getByRole('button', { name: 'More' }).focus();
  await user.keyboard('{Enter}');
  await screen.findByRole('menuitem');
  await user.keyboard('{Enter}');
  await screen.findByRole('dialog');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.getByRole('button', { name: 'More' })).toHaveFocus());
});

it('gives it to the page when what opened the window is gone', async () => {
  const user = userEvent.setup();
  render(<Page kind="dialog" />);
  await user.click(screen.getByRole('button', { name: 'Open' }));
  await user.click(await screen.findByRole('button', { name: 'Take the opener away' }));
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.getByRole('main')).toHaveFocus());
});
