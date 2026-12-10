<template>
  <section class="scheduled-chat-history">
    <h1>{{ t('menu.scheduledChatHistory') }}</h1>
    <t-loading v-if="loading" size="small" />
    <div v-else-if="failed" role="alert">
      <p>{{ t('menu.scheduledChatHistoryLoadFailed') }}</p>
      <t-button variant="outline" @click="loadPage(page)">{{ t('common.retry') }}</t-button>
    </div>
    <p v-else-if="!sessions.length">{{ t('menu.noScheduledChatHistory') }}</p>
    <template v-else>
      <ul class="scheduled-chat-history__list">
        <li v-for="session in sessions" :key="session.id">
          <RouterLink :to="`/platform/chat/${encodeURIComponent(session.id)}`">
            <span>{{ session.title || t('common.untitledSession') }}</span>
            <time :datetime="session.updated_at">{{ dateFormat.format(new Date(session.updated_at)) }}</time>
          </RouterLink>
        </li>
      </ul>
      <t-pagination v-if="total > pageSize" :current="page" :total="total" :page-size="pageSize"
        :show-page-size="false" @current-change="loadPage" />
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { getSessionsList, type SessionSummary } from '@/api/chat'
import { useAuthStore } from '@/stores/auth'

const { t, locale } = useI18n()
const auth = useAuthStore()
const pageSize = 20
const page = ref(1)
const total = ref(0)
const sessions = ref<SessionSummary[]>([])
const loading = ref(false)
const failed = ref(false)
const dateFormat = computed(() => new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }))
let requestVersion = 0

async function loadPage(nextPage: number) {
  const version = ++requestVersion
  page.value = nextPage
  loading.value = true
  failed.value = false
  try {
    const result = await getSessionsList(nextPage, pageSize, undefined, 'automation')
    if (version !== requestVersion) return
    sessions.value = result.data ?? []
    total.value = result.total ?? 0
  } catch {
    if (version === requestVersion) failed.value = true
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

watch(() => auth.currentTenantId, () => {
  sessions.value = []
  total.value = 0
  void loadPage(1)
}, { immediate: true })
onUnmounted(() => { requestVersion++ })
</script>

<style scoped>
.scheduled-chat-history {
  box-sizing: border-box;
  width: min(100%, 880px);
  height: 100%;
  margin: 0 auto;
  padding: 24px;
  overflow: auto;
}

.scheduled-chat-history__list {
  padding: 0;
  list-style: none;
}

.scheduled-chat-history__list a {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  justify-content: space-between;
  padding: 12px 0;
  border-bottom: 1px solid var(--td-component-stroke);
  color: var(--td-text-color-primary);
  overflow-wrap: anywhere;
}

.scheduled-chat-history__list a:hover {
  color: var(--td-brand-color);
}

.scheduled-chat-history__list time {
  color: var(--td-text-color-secondary);
}
</style>
