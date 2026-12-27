<script setup>
import { computed, onMounted, onBeforeUnmount, ref, shallowRef } from 'vue';
import { version } from '../package.json';
import Icon from './Icon.vue';
import Results from './Results.vue';

const api = window.go?.main?.GUIApp;
const info = shallowRef(null);
const selection = shallowRef(null);
const report = shallowRef(null);
const home = ref(true);
const operation = ref('');
const progress = shallowRef({});
const stopping = ref(false);
const error = ref('');
const help = ref(null);
let unsubscribe;

const running = computed(() => ['scan', 'repair'].includes(operation.value));
const repairing = computed(() => operation.value === 'repair');
const progressTitle = computed(() => {
  if (repairing.value) return stopping.value ? '处理完当前文件后停止' : '正在备份并修复';
  if (stopping.value) return '正在停止扫描';
  return progress.value.phase === 'analyze' ? '正在分析时区' : progress.value.total ? '正在读取元数据' : '正在查找文件';
});
const percent = computed(() => progress.value.total
  ? Math.round(progress.value.done / progress.value.total * 100) : undefined);

function showError(err) {
  error.value = err?.message || String(err);
}
function setOperation(kind, total = 0) {
  operation.value = kind;
  stopping.value = false;
  if (!kind) return;
  error.value = '';
  progress.value = { done: 0, total, message: kind === 'repair' ? '等待确认…' : '扫描只读，不会修改文件' };
}

async function refreshInfo() {
  error.value = '';
  if (!api) return showError('请使用 LRTimezoneFix 桌面应用打开本工具。');
  try { info.value = await api.GetAppInfo(); }
  catch (err) { showError(err); }
}

async function choose(method) {
  setOperation('choose');
  let source;
  try { source = await api[method](); }
  catch (err) { showError(err); }
  finally { setOperation(''); }
  if (source?.mode) await scan(source);
}

async function scan(source) {
  if (operation.value || !info.value?.exifToolReady) return;
  setOperation('scan');
  try {
    const next = await api.Scan(source);
    selection.value = source;
    report.value = next;
    home.value = false;
  } catch (err) {
    if (!stopping.value) showError(err);
  } finally { setOperation(''); }
}

async function stop() {
  stopping.value = true;
  try {
    if (repairing.value) await api.StopRepair();
    else await api.CancelScan();
  } catch (err) {
    showError(err);
    stopping.value = false;
  }
}

onMounted(() => {
  unsubscribe = window.runtime?.EventsOn('lrtimezonefix:progress', data => { progress.value = data; });
  window.runtime?.OnFileDrop?.((_x, _y, files) => {
    if (files?.length && !document.querySelector('dialog[open]')) scan({ mode: 'drop', files });
  }, true);
  refreshInfo();
});
onBeforeUnmount(() => {
  unsubscribe?.();
  window.runtime?.OnFileDropOff?.();
});
</script>

<template>
  <div class="shell" :class="{ droppable: !operation && info?.exifToolReady }">
    <header class="topbar" :inert="running">
      <div class="brand">
        <img src="/appicon.svg" alt="" width="36" height="36" draggable="false">
        <strong>LRTimezoneFix</strong><span class="version">v{{ info?.version || version }}</span>
      </div>
      <div class="tools">
        <span class="tool-status" :class="{ ready: info?.exifToolReady }" :title="info?.exifToolPath">
          <i></i>{{ !info ? '正在检测 ExifTool' : info.exifToolReady ? 'ExifTool 已就绪' : 'ExifTool 未就绪' }}
        </span>
        <button class="help-link" @click="help.showModal()"><Icon name="help" :size="17" /> 使用指南</button>
      </div>
    </header>
    <div v-if="info && !info.exifToolReady" class="banner warning" role="alert">
      <Icon name="warning" /><span>{{ info.exifToolError }}。安装后将其所在目录加入 PATH。</span>
      <button class="text-button" @click="refreshInfo">重新检测</button>
    </div>
    <div v-if="error" class="banner danger" role="alert">
      <Icon name="warning" /><span>{{ error }}</span>
      <button class="icon-button" aria-label="关闭提示" @click="error = ''"><Icon name="close" /></button>
    </div>

    <main v-if="home" class="home" :inert="running">
      <section class="welcome">
        <img class="prints" src="/travel.svg" draggable="false" alt="">
        <h1>校正照片时区</h1>
        <p>将文件或文件夹拖到这里，检查 Lightroom 调整拍摄时间后留下的时区偏差。</p>
        <div class="import-actions">
          <button id="folderButton" class="button primary" :disabled="!!operation || !info?.exifToolReady" @click="choose('ChooseFolder')">
            <Icon name="folder" :size="20" />选择文件夹
          </button>
          <button id="filesButton" class="button secondary" :disabled="!!operation || !info?.exifToolReady" @click="choose('ChooseFiles')">
            <Icon name="photo" :size="20" />选择文件
          </button>
        </div>
        <div class="supported">支持 JPG、JPEG 和 XMP 侧车文件<span>·</span>自动扫描子文件夹</div>
        <button v-if="report" class="text-button resume" @click="home = false">返回上次结果 <Icon name="arrow" :size="16" /></button>
      </section>
      <footer class="privacy"><Icon name="shield" :size="16" /> 本地只读扫描，确认修复后自动备份原文件</footer>
    </main>

    <Results v-if="report" v-show="!home" :key="report.sessionId" v-model:report="report"
      :source="selection" :inert="running" @rescan="scan(selection)" @import="home = true; error = ''"
      @operation="setOperation" @error="showError" />

    <div v-if="running" class="overlay">
      <section class="progress-modal" role="dialog" aria-modal="true" aria-labelledby="progressTitle">
        <div class="progress-head">
          <h2 id="progressTitle">{{ progressTitle }}</h2><b v-if="progress.total">{{ percent }}%</b>
        </div>
        <progress :value="percent" max="100"></progress>
        <div class="progress-message" aria-live="polite">
          <span>{{ progress.message }}</span><span v-if="repairing">{{ progress.done }} / {{ progress.total }}</span>
        </div>
        <button :id="repairing ? 'stopRepairButton' : 'cancelScanButton'" class="button secondary" :disabled="stopping" @click="stop">
          {{ stopping ? '正在停止…' : repairing ? '处理完当前文件后停止' : '停止扫描' }}
        </button>
      </section>
    </div>

    <dialog ref="help" class="help-modal" aria-labelledby="helpTitle" @click.self="help.close()">
      <div class="dialog-body">
        <header class="dialog-head">
          <h2 id="helpTitle">使用指南</h2>
          <button class="icon-button" aria-label="关闭指南" autofocus @click="help.close()"><Icon name="close" :size="21" /></button>
        </header>
        <h3>1　选择要检查的照片</h3>
        <p>拖入或选择 JPG、JPEG、XMP 或文件夹，即可开始只读扫描。程序会检查子目录，跳过自动备份目录。不会修改 RAW 或 Lightroom 目录。</p>
        <h3>2　核对建议与 UTC 时刻</h3>
        <p>程序保留拍摄钟面时间，优先根据 GPS 位置和历史时区规则确定偏移。没有可用 GPS 时，通过拍摄与创建时间之差推断。点击文件查看依据，用左右方向键切换。</p>
        <p>默认只勾选原创建时间所代表的 UTC 时刻保持不变的候选。若 UTC 会变化或原时刻未知，请先核对拍摄地和日期，再手动勾选。时区切换附近的照片需人工处理。</p>
        <h3>3　确认修复与恢复备份</h3>
        <p>修复只处理已选文件，包括其他页和筛选范围外的勾选。每个文件先备份到同目录的 ExifTool_Backup_ 时间戳文件夹，写入后再验证。可在已修复文件详情中定位备份，恢复时关闭 Lightroom，再把原文件复制回上一级目录。</p>
        <p class="tip"><b>XMP 侧车文件</b>　先在 Lightroom 中将最新编辑保存到文件。修复后执行“元数据 → 从文件读取元数据”，再检查导出结果。</p>
        <p v-if="info?.exifToolPath" class="tool-path">ExifTool　{{ info.exifToolPath }}</p>
      </div>
    </dialog>
  </div>
</template>
