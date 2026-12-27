<script setup>
import { computed, onMounted, ref, watch } from 'vue';
import Icon from './Icon.vue';
import Thumbnail from './Thumbnail.vue';
import { displayTime, fileName, reviewUTC, utcLabel } from './results.mjs';

const props = defineProps({ file: Object, session: String, checked: Boolean, position: Number, total: Number });
const emit = defineEmits(['navigate', 'close', 'toggle', 'reveal']);
const dialog = ref(null);
const body = ref(null);
const gps = computed(() => props.file.gpsTimezoneReference);
const xmp = computed(() => props.file.fileType === 'XMP');
function timestamp(value, offset) {
  if (!value) return '—';
  if (/(?:Z|[+-]\d{2}:\d{2})$/.test(value)) return displayTime(value);
  return displayTime(value) + ' ' + (offset || '（未标时区）');
}
const failed = computed(() => ['failed', 'unreadable'].includes(props.file.state));
onMounted(() => dialog.value.showModal());
watch(() => props.file, () => { body.value.scrollTop = 0; });
function onKey(event) {
  if (event.key === 'ArrowLeft') emit('navigate', props.position - 1);
  if (event.key === 'ArrowRight') emit('navigate', props.position + 1);
}
</script>

<template>
  <dialog id="detailDrawer" ref="dialog" class="drawer" aria-labelledby="detailName"
    @click.self="dialog.close()" @close="emit('close')" @keydown="onKey">
    <article class="drawer-inner">
      <header class="dialog-head">
        <h2>文件详情</h2>
        <div class="drawer-nav">
          <button class="icon-button" :disabled="position <= 0" aria-label="上一个文件" title="上一个文件（←）" @click="emit('navigate', position - 1)"><Icon name="prev" /></button>
          <span v-if="position >= 0">{{ position + 1 }} / {{ total }}</span>
          <button class="icon-button" :disabled="position >= total - 1" aria-label="下一个文件" title="下一个文件（→）" @click="emit('navigate', position + 1)"><Icon name="next" /></button>
          <button class="icon-button" aria-label="关闭详情" autofocus @click="dialog.close()"><Icon name="close" :size="22" /></button>
        </div>
      </header>
      <div ref="body" class="drawer-content">
        <div class="detail-file">
          <Thumbnail :key="file.index" :file="file" :session="session" />
          <div><h2 id="detailName">{{ fileName(file.displayName) }}</h2><p>{{ file.path }}</p></div>
        </div>
        <div class="reason">
          <span class="state" :class="file.state">{{ file.backupFolder ? '已修复' : file.stateLabel }}</span>
          <p>{{ file.reason || '拍摄时间、创建时间和时区一致。' }}</p>
          <p v-if="file.state === 'failed'">请重新扫描以核对当前文件状态。</p>
        </div>

        <template v-if="!failed">
          <section v-if="file.state === 'candidate'" class="proposal">
            <h3>预计写入</h3>
            <strong class="number">{{ displayTime(file.targetLocal) }} {{ file.targetOffset }}</strong>
            <p>{{ xmp ? '同步 XMP 中的三个拍摄时间字段' : '同步 EXIF、XMP 与 IPTC 时间字段' }}，保留拍摄钟面时间。</p>
          </section>
          <section>
            <h3>文件中的时间</h3>
            <dl>
              <dt>拍摄时间 <small>DateTimeOriginal</small></dt><dd>{{ timestamp(file.dateTimeOriginal, file.offsetTimeOriginal) }}</dd>
              <dt>创建时间 <small>CreateDate</small></dt><dd>{{ timestamp(file.createDate, file.offsetTimeDigitized) }}</dd>
              <template v-if="file.xmpDateCreated">
                <dt>拍摄日期 <small>Photoshop DateCreated</small></dt><dd>{{ timestamp(file.xmpDateCreated) }}</dd>
              </template>
              <template v-if="file.state === 'candidate'">
                <dt>拍摄与创建时间差</dt><dd>{{ file.shift }}</dd>
              </template>
            </dl>
          </section>
          <section v-if="file.state === 'candidate'">
            <h3>UTC 时刻 <span :class="reviewUTC(file) ? 'attention-text' : 'accent-text'">{{ utcLabel(file) }}</span></h3>
            <dl>
              <dt>按原创建时间</dt><dd>{{ file.utcBefore || '缺少创建时区' }}</dd>
              <dt>修复后</dt><dd>{{ file.utcAfter }}</dd>
            </dl>
            <p v-if="reviewUTC(file)" class="attention-text">请核实 GPS 位置与拍摄日期，确认后再勾选这个文件。</p>
          </section>
          <section>
            <h3>GPS 地理时区</h3>
            <dl v-if="gps?.timezone">
              <dt>位置</dt><dd>{{ gps.coordinates }}</dd>
              <dt>时区</dt><dd>{{ gps.timezone }} {{ gps.offset }}</dd>
              <template v-if="gps.referenceTime">
                <dt>当地时间</dt><dd>{{ displayTime(gps.referenceTime) }}</dd>
                <dt>时间来源</dt><dd>{{ gps.dateSource }}</dd>
                <dt>夏令时</dt><dd>{{ gps.dstLabel }}</dd>
              </template>
            </dl>
            <p v-if="gps?.status !== 'available'">{{ gps?.note || '没有可用的 GPS 信息。' }}</p>
          </section>
          <p v-if="xmp" class="tip">XMP 修复后，请在 Lightroom 中选择对应照片，执行“元数据 → 从文件读取元数据”，再重新导出。</p>
          <section v-if="file.backupFolder">
            <h3>修复前的原文件</h3><p>{{ file.backupFolder }}</p>
            <button class="text-button" @click="emit('reveal', true)"><Icon name="backup" :size="16" />定位备份文件</button>
          </section>
        </template>
      </div>
      <footer>
        <button class="button secondary" @click="emit('reveal', false)"><Icon name="folder" :size="16" />在资源管理器中显示</button>
        <label v-if="file.repairable"><input type="checkbox" :checked="checked" @change="emit('toggle')">选择此文件</label>
      </footer>
    </article>
  </dialog>
</template>
