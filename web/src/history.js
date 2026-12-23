// Presentation rules for GET /api/history.

// Bar heights in percent of the busiest day; a day with traffic stays visible.
export function barHeights(days) {
  const max = Math.max(0, ...days.map((day) => day.aircraft));
  return days.map((day) => (day.aircraft > 0 ? Math.max(3, (day.aircraft / max) * 100) : 0));
}

// "2026-01-31" is a local calendar day, which new Date(string) would read as UTC.
export function formatDay(day, locale) {
  const [year, month, date] = day.split('-').map(Number);
  return new Date(year, month - 1, date).toLocaleDateString(locale, { month: 'short', day: 'numeric' });
}
