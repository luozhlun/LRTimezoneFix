<script setup>
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue';
import Icon from './Icon.vue';
import Thumbnail from './Thumbnail.vue';
import DetailDrawer from './DetailDrawer.vue';
import { clockPart, debounce, fileName, filterFiles, paginate, reviewUTC, selectionSummary, utcLabel, PAGE_SIZE } from './results.mjs';

const report = defineModel('report', { required: true });
const props = defineProps({ source: Object });
const emit = defineEmits(['operation', 'error', 'import', 'rescan']);
const api = window.go.main.GUIApp;
const files = computed(() => report.value.files);
const summary = computed(() => report.value.summary);
function fileCaption(file) {
  const name = fileName(file.displayName);
  if (name === file.displayName) return file.fileType === 'XMP' ? 'XMP 侧车' : 'JPEG 照片';
  return file.displayName.slice(0, -name.length - 1);
}
const title = computed(() => {
  const { mode, files: paths, root } = props.source;
  if (mode === 'folder') return fileName(root);
  if (paths.length === 1) return fileName(paths[0]);
  return mode === 'drop' ? `${paths.length} 个扫描来源` : `${paths.length} 个所选文件`;
});
const tabs = computed(() => [
  ['all', '全部', summary.value.total],
  ['candidate', '待修复', summary.value.candidates],
  ['consistent', '时间一致', summary.value.consistent],
  ['ambiguous', '需人工检查', summary.value.ambiguous],
  ['unreadable', '读取失败', summary.value.unreadable],
  ['failed', '修复失败', summary.value.failed],
].filter(([id, , count]) => id !== 'failed' || count));

const selected = ref(new Set(files.value.filter(f => f.repairable && !reviewUTC(f)).map(f => f.index)));
const status = ref('all');
const format = ref('all');
const scope = ref('all');
const query = ref('');
const search = ref('');
const page = ref(1);
const viewport = ref(null);
const detail = shallowRef(null);
const notice = shallowRef(null);
const updateSearch = debounce(value => { search.value = value; });
watch(query, updateSearch);
onBeforeUnmount(updateSearch.cancel);
watch([status, format, scope, search], () => { page.value = 1; });
const matches = computed(() => filterFiles(files.value, status.value, search.value, format.value, scope.value, selected.value));
const pagination = computed(() => paginate(matches.value, page.value));
watch(() => pagination.value.page, value => { page.value = value; });
watch([page, status, format, scope, search], () => viewport.value?.scrollTo(0, 0), { flush: 'post' });
const candidates = computed(() => matches.value.filter(file => file.repairable));
const pageCandidates = computed(() => pagination.value.items.filter(file => file.repairable));
const selection = computed(() => selectionSummary(selected.value, pagination.value.items));
const allChecked = computed(() => pageCandidates.value.length > 0 && pageCandidates.value.every(file => selected.value.has(file.index)));
const someChecked = computed(() => !allChecked.value && pageCandidates.value.some(file => selected.value.has(file.index)));
const reviewCount = computed(() => files.value.filter(reviewUTC).length);
const detailIndex = computed(() => detail.value ? matches.value.indexOf(detail.value) : -1);

function toggle(index, checked) {
  if (checked) selected.value.add(index);
  else selected.value.delete(index);
}
function toggleDetail() {
  const index = detail.value.index;
  const position = detailIndex.value;
  toggle(index, !selected.value.has(index));
  if (scope.value === 'selected' && !selected.value.has(index)) {
    detail.value = matches.value[position] || matches.value[position - 1] || null;
  }
}
function selectPage(checked) {
  pageCandidates.value.forEach(file => toggle(file.index, checked));
}
function showGroup(group = 'all', filter = 'all') {
  query.value = search.value = '';
  format.value = 'all';
  scope.value = group;
  status.value = filter;
  page.value = 1;
}
function navigate(position) {
  if (!matches.value[position]) return;
  detail.value = matches.value[position];
  page.value = Math.floor(position / PAGE_SIZE) + 1;
}
async function reveal(file, backup = false) {
  try {
    if (backup) await api.RevealBackup(report.value.sessionId, file.index);
    else await api.RevealFile(report.value.sessionId, file.index);
  } catch (err) { emit('error', err); }
}
async function repair() {
  const indices = [...selected.value];
  if (!indices.length) return;
  emit('operation', 'repair', indices.length);
  try {
    const result = await api.Repair({ sessionId: report.value.sessionId, indices });
    if (result.cancelled) return;
    const next = files.value.slice();
    let xmp = 0;
    for (const file of result.results) {
      next[file.index] = file;
      selected.value.delete(file.index);
      if (file.backupFolder && file.fileType === 'XMP') xmp++;
    }
    report.value = { ...report.value, files: next, summary: result.summary };
    notice.value = { stopped: result.stopped, remaining: selected.value.size, succeeded: result.succeeded, failed: result.failed, xmp };
    if (!matches.value.length) showGroup();
  } catch (err) { emit('error', err); }
  finally { emit('operation', ''); }
}
</script>

<template>
  <main class="workspace">
    <header class="source-bar">
      <div class="source-title">
        <Icon name="folder" :size="23" />
        <h1 :title="title">{{ title }}</h1>
        <span v-if="report.root && report.root !== title" :title="report.root">{{ report.root }}</span>
      </div>
      <button id="scanButton" class="button secondary" @click="emit('rescan')"><Icon name="refresh" :size="16" />重新扫描</button>
      <button class="button secondary" @click="emit('import')"><Icon name="plus" :size="17" />新扫描</button>
    </header>

    <section v-if="notice" id="repairNotice" class="banner" :class="{ warning: notice.failed }" role="status">
      <Icon :name="notice.failed ? 'warning' : 'check'" />
      <span>
        <b>{{ notice.stopped ? '已安全停止' : '修复完成' }}</b>　{{ notice.succeeded }} 个已验证，{{ notice.failed }} 个失败。
        <template v-if="notice.stopped">{{ notice.remaining }} 个未处理。</template>
        <template v-if="notice.xmp">请在 Lightroom 中为 {{ notice.xmp }} 个 XMP 执行“从文件读取元数据”。</template>
      </span>
      <button v-if="notice.failed" class="text-button" @click="showGroup('all', 'failed')">查看失败项</button>
      <button v-if="notice.succeeded" class="text-button" @click="showGroup('repaired')">查看已修复</button>
      <button class="icon-button" aria-label="关闭修复提示" @click="notice = null"><Icon name="close" /></button>
    </section>

    <section class="results-panel">
      <nav class="tabs" aria-label="按状态筛选">
        <button v-for="[id, label, count] in tabs" :key="id" :aria-pressed="status === id" @click="status = id">
          {{ label }}<span>{{ count }}</span>
        </button>
        <button v-if="reviewCount" class="review-link" :aria-pressed="scope === 'utc'" @click="showGroup(scope === 'utc' ? 'all' : 'utc')"
                title="UTC 时刻会改变或无法比较，默认不勾选">
          <Icon name="warning" :size="15" /> 核对 UTC · {{ reviewCount }}
        </button>
      </nav>
      <div class="filters">
        <label class="search">
          <Icon name="search" :size="17" />
          <input id="searchInput" v-model="query" type="search" placeholder="搜索文件名、路径或时区" aria-label="搜索文件名、路径或时区">
        </label>
        <label class="select">
          <select id="formatFilter" v-model="format" aria-label="文件类型">
            <option value="all">全部类型</option>
            <option value="jpg">JPG / JPEG</option>
            <option value="xmp">XMP 侧车</option>
          </select><Icon name="down" :size="14" />
        </label>
        <label class="select">
          <Icon name="filter" :size="15" />
          <select id="scopeFilter" v-model="scope" aria-label="筛选结果">
            <option value="all">全部结果</option>
            <option value="selected">仅看已选</option>
            <option value="utc">UTC 变化或未知</option>
            <option value="gps">GPS 地理时区</option>
            <option value="inferred">按时间差推断</option>
            <option value="repaired">本次已修复</option>
          </select><Icon name="down" :size="14" />
        </label>
        <button v-if="query || status !== 'all' || format !== 'all' || scope !== 'all'" class="text-button" @click="showGroup()">重置筛选</button>
        <button class="text-button select-matching" :disabled="!candidates.length || scope === 'selected'"
                title="替换当前所有勾选，包括其他页和隐藏的文件" @click="selected = new Set(candidates.map(f => f.index))">
          仅选匹配的 {{ candidates.length }} 项
        </button>
      </div>
      <div ref="viewport" class="table-wrap">
        <table>
          <colgroup><col class="check-col"><col><col class="time-col"><col class="offset-col"><col class="basis-col"><col class="utc-col"><col class="state-col"><col class="more-col"></colgroup>
          <thead>
            <tr>
              <th><input id="selectAllCandidates" type="checkbox" aria-label="选择本页可修复文件" title="选择本页可修复文件"
                :checked="allChecked" :indeterminate="someChecked" :disabled="!pageCandidates.length" @change="selectPage($event.target.checked)"></th>
              <th>文件</th><th>拍摄时间</th><th>时区偏移</th><th>判断依据</th><th>UTC 时刻</th><th>状态</th><th></th>
            </tr>
          </thead>
          <tbody id="resultsBody">
            <tr v-for="file in pagination.items" :key="file.index" :class="{ selected: selected.has(file.index) }" @click="detail = file">
              <td @click.stop><input class="row-check" type="checkbox" :aria-label="`选择 ${file.displayName}`" :checked="selected.has(file.index)"
                :disabled="!file.repairable" @change="toggle(file.index, $event.target.checked)"></td>
              <td>
                <div class="file-cell">
                  <Thumbnail :session="report.sessionId" :file="file" />
                  <div>
                    <button class="file-name" :title="file.path" @click.stop="detail = file">{{ fileName(file.displayName) }}</button>
                    <small v-if="file.state === 'failed' || file.state === 'unreadable'" class="error-text" :title="file.reason">{{ file.reason }}</small>
                    <small v-else :title="file.path">{{ fileCaption(file) }}</small>
                  </div>
                </div>
              </td>
              <td class="number" :title="file.dateTimeOriginal">{{ clockPart(file.dateTimeOriginal).slice(0, 19) }}</td>
              <td>
                <div v-if="file.state === 'maintenance'" class="muted">仅刷新摘要</div>
                <div v-else class="offsets number">
                  <template v-if="file.repairable && file.offsetTimeOriginal === file.targetOffset">同步至 <b>{{ file.targetOffset }}</b></template>
                  <template v-else>
                    <span>{{ file.offsetTimeOriginal || '—' }}</span>
                    <template v-if="file.repairable"><Icon name="arrow" :size="14" /><b>{{ file.targetOffset }}</b></template>
                  </template>
                </div>
              </td>
              <td>
                <div v-if="file.gpsTimezoneReference?.status === 'available'" class="basis" :title="file.gpsTimezoneReference.timezone">
                  <Icon name="pin" :size="15" /><span>{{ file.gpsTimezoneReference.timezone }}</span>
                </div>
                <div v-else-if="file.state === 'candidate'" class="basis"><Icon name="clock" :size="15" />时间差 {{ file.shift }}</div>
                <span v-else-if="file.state === 'maintenance'" class="muted">IPTC 摘要</span>
                <span v-else class="muted">—</span>
              </td>
              <td :class="reviewUTC(file) ? 'attention-text' : 'muted'">{{ utcLabel(file) }}</td>
              <td><span class="state" :class="file.state" :title="file.reason">{{ file.backupFolder ? '已修复' : file.stateLabel }}</span></td>
              <td><button class="icon-button" :aria-label="`定位 ${file.displayName}`" title="在资源管理器中显示" @click.stop="reveal(file)"><Icon name="reveal" :size="16" /></button></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!matches.length" class="empty-results">
          <Icon name="search" :size="25" /><h3>没有符合条件的文件</h3>
          <button class="text-button" @click="showGroup()">显示全部结果</button>
        </div>
      </div>
      <nav class="pagination" aria-label="文件分页">
        <span>共 {{ matches.length }} 个文件</span>
        <button id="previousPageButton" class="icon-button" :disabled="pagination.page <= 1" aria-label="上一页" @click="page--"><Icon name="prev" :size="16" /></button>
        <span id="pageStatus">第 {{ pagination.page }} / {{ pagination.pageCount }} 页</span>
        <button id="nextPageButton" class="icon-button" :disabled="pagination.page >= pagination.pageCount" aria-label="下一页" @click="page++"><Icon name="next" :size="16" /></button>
      </nav>
    </section>
    <footer class="action-bar">
      <strong id="selectedCount">已选择 {{ selected.size }} 个文件</strong>
      <span v-if="selection.hidden" id="selectionHint">含本页外 {{ selection.hidden }} 个</span>
      <button id="clearSelectionButton" class="text-button" :disabled="!selected.size" @click="selected.clear()">清除选择</button>
      <span class="protection"><Icon name="shield" :size="16" />修复前备份，写入后验证</span>
      <button id="repairButton" class="button primary" :disabled="!selected.size" @click="repair">修复所选文件 <Icon name="arrow" :size="17" /></button>
    </footer>

    <DetailDrawer v-if="detail" :file="detail" :session="report.sessionId" :checked="selected.has(detail.index)"
      :position="detailIndex" :total="matches.length" @navigate="navigate" @close="detail = null"
      @toggle="toggleDetail" @reveal="reveal(detail, $event)" />
  </main>
</template>
