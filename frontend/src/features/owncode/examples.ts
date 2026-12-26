/** What a new card starts with: small, working, and in the colors of the page. */
export const TABLE_EXAMPLE = `<ul id="list"></ul>
<script>
  mad.on(({ columns, rows }) => {
    const list = document.getElementById('list');
    list.replaceChildren(
      ...rows.map((row) => {
        const line = document.createElement('li');
        line.textContent = columns.map((name, i) => name + ': ' + row[i]).join(' · ');
        return line;
      }),
    );
  });
</script>`;

export const CARD_EXAMPLE = `<p id="text"></p>
<script>
  mad.on(({ cards, filters }) => {
    // Each card has { columns, rows }, by the name that you gave it.
    const names = Object.keys(cards);
    document.getElementById('text').textContent = names
      .map((name) => name + ': ' + (cards[name]?.rows.length ?? 0))
      .join(' · ');
  });
  // mad.filter('region', 'South') changes a filter of the dashboard.
</script>`;
