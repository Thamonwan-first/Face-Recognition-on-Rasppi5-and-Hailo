/**
 * Thai date and time formatting utilities
 */

function asUtcDateString(dateStr) {
  return dateStr.endsWith('Z') || dateStr.includes('+') ? dateStr : `${dateStr}Z`;
}

export function formatThaiDateTime(dateStr, fallback = '-') {
  if (!dateStr || dateStr === '-') return fallback;
  try {
    return new Date(asUtcDateString(dateStr)).toLocaleString('th-TH');
  } catch {
    return fallback;
  }
}

export function formatThaiDate(dateStr, fallback = '-') {
  if (!dateStr || dateStr === '-') return fallback;
  try {
    const d = new Date(dateStr);
    return d.toLocaleDateString('th-TH', { year: 'numeric', month: 'short', day: 'numeric' });
  } catch {
    return dateStr || fallback;
  }
}

export function formatThaiTime(isoStr, fallback = '-') {
  if (!isoStr || isoStr === '-') return fallback;
  try {
    return new Date(asUtcDateString(isoStr)).toLocaleTimeString('th-TH', { hour: '2-digit', minute: '2-digit', second: '2-digit' }) + ' น.';
  } catch {
    return isoStr || fallback;
  }
}
