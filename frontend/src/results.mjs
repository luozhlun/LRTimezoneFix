const PAGE_SIZE = 100;
const SEARCH_DEBOUNCE_MS = 150;
const THUMBNAIL_CACHE_LIMIT = 300;

function reviewUTC(file) {
  return file.repairable && (!file.utcBefore || file.utcBefore !== file.utcAfter);
}

function utcLabel(file) {
  if (!file.repairable) return '—';
  if (!file.utcBefore) return '原时刻未知';
  return file.utcBefore === file.utcAfter ? '保持不变' : '时刻将改变';
}

function filterFiles(files, status = 'all', search = '', format = 'all', scope = 'all', selected) {
  const query = search.trim().toLowerCase();
  return files.filter(file => {
    if (status === 'candidate' && !file.repairable) return false;
    if (status === 'attention' && !['ambiguous', 'unreadable', 'failed'].includes(file.state)) return false;
    if (status !== 'all' && status !== 'candidate' && status !== 'attention' && file.state !== status) return false;
    if (format !== 'all' && (format === 'xmp') !== (file.fileType === 'XMP')) return false;
    if (scope === 'selected' && !selected.has(file.index)) return false;
    if (scope === 'repaired' && !file.backupFolder) return false;
    if (scope === 'utc' && !reviewUTC(file)) return false;
    if (scope === 'gps' && file.gpsTimezoneReference?.status !== 'available') return false;
    if (scope === 'inferred' && (file.state !== 'candidate' || file.gpsTimezoneReference?.status === 'available')) return false;
    return !query || [file.path, file.displayName, file.gpsTimezoneReference?.timezone, file.targetOffset]
      .some(value => value?.toLowerCase().includes(query));
  });
}

const displayTime = value => (value || '—').replace(/^(\d{4}):(\d{2}):(\d{2})/, '$1-$2-$3');
const fileName = path => path.split(/[\\/]/).pop() || path;
const clockPart = value => displayTime(value).replace(/(Z|[+-]\d{2}:\d{2})$/, '');

function paginate(items = [], page = 1, pageSize = PAGE_SIZE) {
  const safePageSize = Math.max(1, Number(pageSize) || PAGE_SIZE);
  const pageCount = Math.max(1, Math.ceil(items.length / safePageSize));
  const safePage = Math.min(pageCount, Math.max(1, Number(page) || 1));
  const start = (safePage - 1) * safePageSize;
  return {
    page: safePage,
    pageCount,
    items: items.slice(start, start + safePageSize),
  };
}

function selectionSummary(selected, pageFiles = []) {
  const selectedSet = selected instanceof Set ? selected : new Set(selected || []);
  const onPage = pageFiles.filter(file => selectedSet.has(file.index)).length;
  return {
    total: selectedSet.size,
    onPage,
    hidden: Math.max(0, selectedSet.size - onPage),
  };
}

function cacheThumbnail(cache, key, data) {
  if (!cache.has(key) && cache.size >= THUMBNAIL_CACHE_LIMIT) {
    cache.delete(cache.keys().next().value);
  }
  cache.set(key, data || '');
}

function debounce(callback, delay = SEARCH_DEBOUNCE_MS) {
  let timer = 0;
  const debounced = (...args) => {
    window.clearTimeout(timer);
    timer = window.setTimeout(() => callback(...args), delay);
  };
  debounced.cancel = () => {
    window.clearTimeout(timer);
    timer = 0;
  };
  return debounced;
}

export {
  PAGE_SIZE, THUMBNAIL_CACHE_LIMIT, cacheThumbnail, debounce, filterFiles, paginate, selectionSummary,
  reviewUTC, utcLabel, displayTime, fileName, clockPart,
};
