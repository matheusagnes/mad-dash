import { useNavigate } from 'react-router';

/** Takes whoever proved an old password to the page that chooses the new one. */
export function useRenewal() {
  const navigate = useNavigate();
  return (secret: string) =>
    void navigate(`/redefinir-senha#token=${encodeURIComponent(secret)}`, {
      replace: true,
      state: { expired: true },
    });
}
