import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { useTransformPlans } from '../queries';

/** The tables that an assistant asked for. It draws nothing without one, or for who does not decide. */
export function WaitingTransformPlans() {
  const { t } = useTranslation('transforms');
  const { can } = useCurrentRole();
  const plans = useTransformPlans(can('transforms'));
  const waiting = (plans.data ?? []).filter((plan) => plan.status === 'waiting');
  if (waiting.length === 0) return null;
  return (
    <section
      aria-labelledby="transform-plans"
      className="flex flex-col gap-2 rounded-lg border border-border p-4 text-sm"
    >
      <h2 id="transform-plans" className="font-semibold">
        {t('plan.waiting', { count: waiting.length })}
      </h2>
      <ul className="flex flex-col gap-1">
        {waiting.map((plan) => (
          <li key={plan.ulid}>
            <Link
              to={`/lake/transform-plans/${plan.ulid}`}
              className="break-words underline underline-offset-4"
            >
              {t(plan.changes ? 'plan.change' : 'plan.new', {
                table: plan.before?.label ?? plan.wish.label,
              })}
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
