/**
 * Create / rename a collection: name + one of the eight palette tokens.
 * Deliberately tiny — collections are a filing aid, not a resource with its
 * own screen, so there is no route and no description field here.
 *
 * The form state lives in {@link CollectionForm}, which Radix unmounts with
 * the dialog: every open therefore starts from the current values without a
 * reset effect, and a cancelled edit never leaks into the next one.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AccessSection } from '@/features/access/components/AccessSection';
import { CustomerField } from '@/features/customers/CustomerField';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { collectionColorVar } from '../colors';
import { useCreateCollection, useUpdateCollection } from '../queries';
import { COLLECTION_COLORS, type Collection, type CollectionColor } from '../types';

const NAME_MAX = 120;

function CollectionForm({
  collection,
  customer,
  onDone,
  onCreated,
}: {
  collection: Collection | null;
  customer: string;
  onDone: () => void;
  onCreated?: (collection: Collection) => void;
}) {
  const { t } = useTranslation('common');
  const createMutation = useCreateCollection();
  const updateMutation = useUpdateCollection();

  const [name, setName] = useState(collection?.name ?? '');
  const [customerUlid, setCustomerUlid] = useState(collection?.customer?.ulid ?? customer);
  const [color, setColor] = useState<CollectionColor>(collection?.color ?? 'blue');

  const pending = createMutation.isPending || updateMutation.isPending;
  const trimmed = name.trim();

  const submit = () => {
    if (trimmed === '' || pending) return;

    const onError = (error: unknown) =>
      toast.error(error instanceof ApiError ? error.message : String(error));

    if (collection) {
      updateMutation.mutate(
        {
          ulid: collection.ulid,
          name: trimmed,
          color,
          ...(customerUlid === (collection.customer?.ulid ?? '')
            ? {}
            : { customerUlid: customerUlid || null }),
        },
        { onSuccess: onDone, onError },
      );
      return;
    }

    createMutation.mutate(
      { name: trimmed, color, ...(customerUlid ? { customerUlid } : {}) },
      {
        onSuccess: (created) => {
          onDone();
          onCreated?.(created);
        },
        onError,
      },
    );
  };

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="collection-name">{t('collections.create.name')}</Label>
        <Input
          id="collection-name"
          autoFocus
          maxLength={NAME_MAX}
          value={name}
          onChange={(event) => setName(event.target.value)}
          placeholder={t('collections.create.namePlaceholder')}
        />
      </div>

      <div className="flex flex-col gap-1.5">
        <span className="text-sm font-medium">{t('collections.create.color')}</span>
        <div className="flex flex-wrap gap-2">
          {COLLECTION_COLORS.map((token) => (
            <button
              key={token}
              type="button"
              aria-label={t(`collections.colors.${token}`)}
              aria-pressed={color === token}
              onClick={() => setColor(token)}
              className={`h-7 w-7 rounded-full border-2 transition-transform ${
                color === token ? 'scale-110 border-foreground' : 'border-transparent'
              }`}
              style={{ backgroundColor: collectionColorVar(token) }}
            />
          ))}
        </div>
      </div>

      <CustomerField
        value={customerUlid}
        now={collection?.customer}
        isNew={!collection}
        disabled={pending}
        onChange={setCustomerUlid}
      />

      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('cancel')}
        </Button>
        <Button type="submit" disabled={trimmed === '' || pending}>
          {collection ? t('save') : t('collections.create.submit')}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function CollectionDialog({
  open,
  onOpenChange,
  collection = null,
  customer = '',
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Present = rename/re-colour that collection; absent = create a new one. */
  collection?: Collection | null;
  /** The customer that a new one begins with. */
  customer?: string;
  onCreated?: (collection: Collection) => void;
}) {
  const { t } = useTranslation('common');

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {collection ? t('collections.edit.title') : t('collections.create.title')}
          </DialogTitle>
          <DialogDescription>{t('collections.create.description')}</DialogDescription>
        </DialogHeader>

        <CollectionForm
          key={collection?.ulid ?? 'new'}
          collection={collection}
          customer={customer}
          onDone={() => onOpenChange(false)}
          onCreated={onCreated}
        />

        {/*
          Only when EDITING: access needs a persisted subject, and a folder is
          born org-visible. AccessSection requires effective manage access before
          it renders controls or loads the grant list.
        */}
        {collection && (
          <AccessSection
            subject="collections"
            ulid={collection.ulid}
            canManageAccess={collection.permissions?.canManageAccess}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
