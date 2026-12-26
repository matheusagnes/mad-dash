/** What to do at a service first. The texts are a list in the translations, or nothing. */
export function Steps({ of }: { of: unknown }) {
  if (!Array.isArray(of) || of.length === 0) return null;
  return (
    <ol className="flex list-decimal flex-col gap-2 pl-5 text-sm">
      {(of as string[]).map((step) => (
        <li key={step}>{step}</li>
      ))}
    </ol>
  );
}
