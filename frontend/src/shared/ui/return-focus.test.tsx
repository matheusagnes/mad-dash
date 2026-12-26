import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { expect, it } from 'vitest';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogTitle,
} from './alert-dialog';
import { Dialog, DialogContent, DialogTitle } from './dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from './dropdown-menu';
import { Sheet, SheetContent } from './sheet';

function Page() {
  const [open, setOpen] = useState('');
  const overlay = (name: string) => ({
    open: open === name,
    onOpenChange: (next: boolean) => setOpen(next ? name : ''),
  });

  return (
    <>
      {['dialog', 'alert', 'sheet'].map((name) => (
        <button key={name} type="button" onClick={() => setOpen(name)}>
          {name}
        </button>
      ))}
      <DropdownMenu>
        <DropdownMenuTrigger>menu</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => setOpen('dialog')}>inside</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog {...overlay('dialog')}>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle>Title</DialogTitle>
          <input autoFocus />
        </DialogContent>
      </Dialog>
      <AlertDialog {...overlay('alert')}>
        <AlertDialogContent aria-describedby={undefined}>
          <AlertDialogTitle>Title</AlertDialogTitle>
          <AlertDialogCancel>No</AlertDialogCancel>
        </AlertDialogContent>
      </AlertDialog>
      <Sheet {...overlay('sheet')}>
        <SheetContent aria-describedby={undefined}>
          <DialogTitle>Title</DialogTitle>
        </SheetContent>
      </Sheet>
    </>
  );
}

it.each(['dialog', 'alert', 'sheet'])(
  'gives the focus back to what opened the %s',
  async (name) => {
    render(<Page />);
    const button = screen.getByRole('button', { name });
    for (let time = 0; time < 2; time++) {
      await userEvent.click(button);
      expect(document.body).not.toHaveFocus();
      expect(button).not.toHaveFocus();
      await userEvent.keyboard('{Escape}');
      await waitFor(() => expect(button).toHaveFocus());
    }
  },
);

it('gives it to the button of the menu when an item of it opened the dialog', async () => {
  render(<Page />);
  await userEvent.click(screen.getByRole('button', { name: 'menu' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'inside' }));
  await screen.findByRole('dialog');
  await userEvent.keyboard('{Escape}');
  await waitFor(() => expect(screen.getByRole('button', { name: 'menu' })).toHaveFocus());
});
