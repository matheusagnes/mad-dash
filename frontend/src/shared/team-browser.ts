// The organizations that people use in this browser. The page of a public link says them, so that
// whoever made the link and opens it is not counted as a visit. It is no secret and opens nothing.
const KEY = 'md.teams';
const MOST = 20;

export function teamsHere(): string[] {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(KEY) ?? '[]');
    return Array.isArray(stored) ? stored.filter((one) => typeof one === 'string') : [];
  } catch {
    return [];
  }
}

export function rememberTeam(organization: string): void {
  const known = teamsHere();
  if (known[0] === organization) return;
  const teams = [organization, ...known.filter((one) => one !== organization)].slice(0, MOST);
  try {
    localStorage.setItem(KEY, JSON.stringify(teams));
  } catch {
    // Without storage, their visits count.
  }
}
