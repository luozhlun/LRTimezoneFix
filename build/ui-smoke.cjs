// Optional browser integration check: PLAYWRIGHT_MODULE may point to an existing
// Playwright installation. Requires Microsoft Edge; does not touch real photos.
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const http = require('node:http');
const fs = require('node:fs');
const path = require('node:path');

(async () => {
  const root = path.resolve(__dirname, '../frontend/dist');
  const server = http.createServer((req, res) => {
    const file = path.join(root, req.url === '/' ? 'index.html' : req.url.split('?')[0]);
    res.setHeader('Content-Type', ({ '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.html': 'text/html' })[path.extname(file)] || 'application/octet-stream');
    fs.createReadStream(file).on('error', () => { res.statusCode = 404; res.end(); }).pipe(res);
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const browser = await chromium.launch({ channel: 'msedge', headless: true });
  try {
    const page = await browser.newPage({ viewport: { width: 1240, height: 820 } });
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.addInitScript(() => {
      const files = Array.from({ length: 10000 }, (_, index) => ({
        index, displayName: `Photo_${String(index).padStart(5, '0')}.${index % 10 === 0 ? 'xmp' : 'jpg'}`,
        fileType: index % 10 === 0 ? 'XMP' : 'JPG',
        path: `D:\\Photos\\Photo_${String(index).padStart(5, '0')}.${index % 10 === 0 ? 'xmp' : 'jpg'}`, state: 'candidate',
        stateLabel: '待修复', repairable: true, reason: '拍摄时间已平移，创建时间仍使用原时区。',
        utcBefore: '2025-10-01 04:39:15', utcAfter: '2025-10-01 04:39:15',
        gpsTimezoneReference: index % 3 === 0 ? {
          status: 'available', timezone: 'Asia/Tokyo', coordinates: '33.638585, 130.196505',
          referenceTime: '2025:10:01 13:39:15', dateSource: 'GPS UTC 时间', offset: '+09:00', dstLabel: '否'
        } : { status: 'missing_gps' },
        dateTimeOriginal: '2025:10:01 13:39:15', createDate: '2025:10:01 12:39:15',
        offsetTimeOriginal: '+08:00', offsetTimeDigitized: '+08:00',
        targetLocal: '2025:10:01 13:39:15', targetOffset: '+09:00', shift: '+01:00'
      }));
      Object.assign(files[1], { utcAfter: '2025-10-01 11:39:15', targetOffset: '+02:00',
        gpsTimezoneReference: { status: 'available', timezone: 'Europe/Paris' } });
      Object.assign(files[2], { state: 'consistent', stateLabel: '时间一致', repairable: false });
      Object.assign(files[3], { state: 'ambiguous', stateLabel: '需人工检查', repairable: false });
      Object.assign(files[4], { state: 'unreadable', stateLabel: '读取失败', repairable: false, reason: '无法读取文件' });
      Object.assign(files[5], { utcBefore: '', gpsTimezoneReference: { status: 'available', timezone: 'Asia/Tokyo' } });
      window.scanCount = 0;
      window.runtime = { EventsOn() {}, OnFileDrop(handler) { window.drop = handler; } };
      window.go = { main: { GUIApp: {
        GetAppInfo: async () => ({ version: '3.0.0', exifToolReady: true }),
        ChooseFolder: async () => ({ mode: 'folder', root: 'D:\\Photos' }),
        Scan: async () => ({ sessionId: String(++window.scanCount), root: 'D:\\Photos', files,
          summary: { total: files.length, candidates: files.length - 3, consistent: 1, ambiguous: 1, unreadable: 1, failed: 0 } }),
        GetThumbnail: async (_, index) => { if (index % 10 === 0) throw new Error('XMP must not request thumbnails'); return ''; },
        Repair: async ({ indices }) => {
          window.lastRequest = indices;
          if (!window.partial) return { cancelled: true };
          return { succeeded: 1, failed: 1, stopped: true, results: [
            { ...files[0], state: 'consistent', repairable: false, stateLabel: '时间一致', backupFolder: 'ExifTool_Backup_20260906_120000' },
            { ...files[1], state: 'failed', repairable: false, stateLabel: '修复失败', reason: 'write failed; restored' }
          ], summary: { total: files.length, candidates: files.length - 5, consistent: 2, ambiguous: 1, unreadable: 1, failed: 1 } };
        }
      } } };
    });
    await page.goto(`http://127.0.0.1:${server.address().port}/`);
    if (process.env.UI_SCREENSHOT_DIR) await page.screenshot({ path: path.join(process.env.UI_SCREENSHOT_DIR, 'welcome.png') });
    await page.getByRole('button', { name: '选择文件夹', exact: true }).click();
    await page.waitForFunction(() => document.querySelectorAll('#resultsBody tr').length === 100);
    assert.equal(await page.locator('#resultsBody tr').count(), 100);
    assert.match(await page.locator('#selectedCount').innerText(), /9995/);
    if (process.env.UI_SCREENSHOT_DIR) await page.screenshot({ path: path.join(process.env.UI_SCREENSHOT_DIR, 'results.png') });
    await page.locator('#formatFilter').selectOption('xmp');
    assert.equal(await page.locator('#resultsBody tr').count(), 100);
    assert.match(await page.locator('#pageStatus').innerText(), /10 页/);
    await page.locator('#formatFilter').selectOption('all');
    await page.locator('#nextPageButton').click();
    assert.match(await page.locator('#resultsBody').innerText(), /Photo_00100/);
    await page.locator('#selectAllCandidates').uncheck();
    assert.match(await page.locator('#selectedCount').innerText(), /9895/);
    await page.locator('#previousPageButton').click();
    assert.equal(await page.locator('.row-check:checked').count(), 95);
    await page.locator('.review-link').click();
    assert.equal(await page.locator('#resultsBody tr').count(), 2);
    assert.equal(await page.locator('.row-check:checked').count(), 0);
    await page.locator('.review-link').click();
    await page.locator('#searchInput').fill('Photo_09999');
    await page.waitForFunction(() => document.querySelectorAll('#resultsBody tr').length === 1);
    assert.match(await page.locator('#resultsBody').innerText(), /Photo_09999/);
    await page.locator('#resultsBody tr .file-name').click();
    await page.locator('#detailDrawer[open]').waitFor();
    await page.keyboard.press('Escape');
    await page.locator('#detailDrawer').waitFor({ state: 'hidden' });
    await page.locator('#repairButton').click();
    await page.waitForFunction(() => !document.querySelector('#repairButton').disabled);
    assert.match(await page.locator('#selectedCount').innerText(), /9895/);
    await page.locator('#searchInput').fill('');
    await page.waitForFunction(() => document.querySelectorAll('#resultsBody tr').length === 100);
    await page.locator('#clearSelectionButton').click();
    assert.equal(await page.locator('#repairButton').isDisabled(), true);
    await page.locator('#resultsBody tr .file-name').first().click();
    await page.locator('#detailDrawer[open]').waitFor();
    if (process.env.UI_SCREENSHOT_DIR) await page.screenshot({ path: path.join(process.env.UI_SCREENSHOT_DIR, 'detail.png') });
    await page.keyboard.press('ArrowRight');
    assert.match(await page.locator('#detailName').innerText(), /Photo_00001/);
    await page.keyboard.press('Escape');
    for (const index of [0, 1, 6]) await page.locator('.row-check').nth(index).check();
    await page.evaluate(() => { window.partial = true; });
    await page.locator('#repairButton').click();
    await page.locator('#repairNotice').waitFor();
    assert.deepEqual(await page.evaluate(() => window.lastRequest), [0, 1, 6]);
    assert.equal(await page.evaluate(() => window.scanCount), 1);
    assert.match(await page.locator('#repairNotice').innerText(), /从文件读取元数据/);
    assert.equal(await page.locator('.row-check:checked').count(), 1);
    await page.getByText('查看失败项').click();
    assert.match(await page.locator('#resultsBody').innerText(), /write failed; restored/);
    await page.getByText('重置筛选').click();
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.setViewportSize({ width: 980, height: 680 });
    await page.locator('#searchInput').fill('');
    await page.waitForFunction(() => document.querySelectorAll('#resultsBody tr').length === 100);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    if (process.env.UI_SCREENSHOT_DIR) await page.screenshot({ path: path.join(process.env.UI_SCREENSHOT_DIR, 'dark.png'), animations: 'disabled' });
    assert.equal(await page.locator('.table-wrap').evaluate(el => el.scrollWidth <= el.clientWidth), true);
    await page.locator('.review-link').click();
    await page.locator('.select-matching').click();
    assert.equal(await page.locator('.row-check:checked').count(), 1);
    assert.match(await page.locator('#selectedCount').innerText(), /已选择 1 个/);
    await page.evaluate(() => window.drop(0, 0, ['D:\\\\Photos']));
    await page.waitForFunction(() => window.scanCount === 2);
    assert.deepEqual(errors, []);
    console.log('PASS: 10,000 photos, 100-row pagination, cross-page selection, search, UTC review, drawer, partial repair, file drop; no browser errors.');
  } finally { await browser.close(); server.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
