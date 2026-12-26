import { useTranslation } from 'react-i18next';
import { Callback } from '@/features/connectors/CallbackPage';
import { finishLogin } from './api';

/** Where a network sends the browser back to. The address is in the app of each organization there. */
export function PostsCallbackPage() {
  const { t } = useTranslation('posts');
  return (
    <Callback
      finish={finishLogin}
      changed="posts"
      to={() => '/posts/accounts'}
      again={{ to: '/posts/accounts', label: t('accounts.nav') }}
    />
  );
}
