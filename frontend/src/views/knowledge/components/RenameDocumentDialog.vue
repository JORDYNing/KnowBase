<script setup lang="ts">
import { ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { MessagePlugin } from 'tdesign-vue-next';
import { renameKnowledgeFile } from '@/api/knowledge-base';

const props = defineProps<{
  visible: boolean;
  canRename: boolean;
  item: { id: string; type?: string; original_file_name?: string; file_name?: string; title?: string } | null;
}>();
const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void;
  (e: 'saved', value: { id: string; file_name: string; title: string }): void;
}>();
const { t } = useI18n();
const name = ref('');
const suffix = ref('');
const error = ref('');
const submitting = ref(false);
watch(() => props.visible, visible => {
  if (visible) {
    const fileName = props.item?.original_file_name || props.item?.file_name || props.item?.title || '';
    const dot = fileName.lastIndexOf('.');
    suffix.value = dot >= 0 ? fileName.slice(dot) : '';
    name.value = dot >= 0 ? fileName.slice(0, dot) : fileName;
    error.value = '';
  }
}, { immediate: true });

function close() {
  if (!submitting.value) emit('update:visible', false);
}
async function save() {
  if (submitting.value || !props.visible || !props.canRename || props.item?.type !== 'file') return;
  const baseName = name.value.trim();
  const fileName = baseName + suffix.value;
  error.value = !baseName ? t('knowledgeBase.renameNameRequired')
    : Array.from(fileName).length > 255 ? t('knowledgeBase.renameNameTooLong')
    : /[/\\\p{Cc}]/u.test(fileName) || baseName === '.' || baseName === '..' ? t('knowledgeBase.renameNameInvalid')
    : !suffix.value && baseName.includes('.') ? t('knowledgeBase.renameTypeUnchanged') : '';
  if (error.value) return;
  const id = props.item.id;
  submitting.value = true;
  try {
    const result: any = await renameKnowledgeFile(id, fileName);
    if (!result?.success) throw new Error(result?.message || t('knowledgeBase.renameFailed'));
    emit('saved', { id, file_name: result.data?.file_name || fileName, title: result.data?.title || fileName });
    emit('update:visible', false);
    MessagePlugin.success(t('knowledgeBase.renameSuccess'));
  } catch (cause: any) {
    error.value = cause?.message || t('knowledgeBase.renameFailed');
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <t-dialog :visible="visible" :header="t('knowledgeBase.renameDocument')" width="min(440px, calc(100vw - 32px))"
    :close-on-overlay-click="false" :close-on-esc-keydown="!submitting" :close-btn="!submitting"
    :confirm-btn="{ content: t('common.confirm'), loading: submitting, disabled: !canRename }"
    :cancel-btn="{ content: t('common.cancel'), disabled: submitting }" @confirm="save" @close="close">
    <label class="rename-file-label">
      <span>{{ t('knowledgeBase.renameFileName') }}</span>
    <t-input v-if="visible" v-model="name" autofocus :disabled="submitting"
      :placeholder="t('knowledgeBase.renamePlaceholder')" :status="error ? 'error' : undefined"
      :aria-invalid="!!error" aria-describedby="rename-knowledge-file-hint rename-knowledge-file-error" @enter="save" @change="error = ''">
      <template v-if="suffix" #suffix><span class="rename-file-suffix">{{ suffix }}</span></template>
    </t-input>
    </label>
    <p id="rename-knowledge-file-hint" class="rename-file-hint">{{ t('knowledgeBase.renameTypeUnchanged') }}</p>
    <p v-if="error" id="rename-knowledge-file-error" class="rename-file-error" role="alert">{{ error }}</p>
  </t-dialog>
</template>

<style scoped>
.rename-file-label { display: block; }
.rename-file-label > span { display: block; margin-bottom: 8px; }
.rename-file-hint { margin: 8px 0 0; color: var(--td-text-color-secondary); font-size: var(--app-text-base); }
.rename-file-suffix { color: var(--td-text-color-secondary); }
.rename-file-error { margin: 8px 0 0; color: var(--td-error-color); font-size: var(--app-text-base); }
</style>
