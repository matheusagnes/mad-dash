import { useTranslation } from 'react-i18next';
import { Callback } from '@/features/connectors/CallbackPage';
import { ADS_SERVICE } from '@/features/ads/api';
import { finishLogin, type Login } from './api';

const next = ({ service }: Login) =>
  service === ADS_SERVICE ? '/campaigns/accounts' : '/posts/accounts';

/** Where a network sends the browser back to. The address is in the app of each organization there. */
export function PostsCallbackPage() {
  const { t } = useTranslation('posts');
  return (
    <Callback
      finish={finishLogin}
      changed="posts"
      to={next}
      again={{ to: '/posts/accounts', label: t('accounts.nav') }}
    />
  );
}
