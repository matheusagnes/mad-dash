// The title of a block. In a card, which has a head of its own, the block comes without one and
// all of the room is for what it draws.

export function BlockHead({ title, unit }: { title?: string; unit?: string }) {
  if (!title) return null;
  return (
    <div className="block-head">
      <span className="block-title">{title}</span>
      {unit && <span className="block-unit">{unit}</span>}
    </div>
  );
}
