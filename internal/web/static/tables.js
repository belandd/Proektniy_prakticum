// На узких экранах строки становятся карточками. Подписи берём из заголовков таблицы.
for (const table of document.querySelectorAll(".table-wrap .t")) {
  const headers = table.tHead?.rows[0]?.cells;
  if (!headers || !table.tBodies.length) continue;
  for (const row of table.tBodies[0].rows) {
    for (const cell of row.cells) {
      cell.dataset.label = headers[cell.cellIndex]?.textContent.trim() || "";
    }
  }
  table.classList.add("cards");
}
