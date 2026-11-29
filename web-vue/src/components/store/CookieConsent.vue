<script setup lang="ts">
// Banner đồng ý cookie của web bán hàng công khai. Chỉ hiện khi lib/adTracking.ts quyết định cần hỏi
// (website có pixel quảng cáo và khách ở nơi luật yêu cầu, hoặc chủ shop chọn "luôn hỏi").
import { acceptConsent, adConsentUi, declineConsent } from '../../lib/adTracking'
import { t } from '../../lib/i18n'
</script>

<template>
  <div
    v-if="adConsentUi.visible"
    role="dialog"
    aria-live="polite"
    data-testid="cookie-banner"
    data-no-track
    class="fixed inset-x-0 bottom-0 z-[400] flex justify-center p-3 sm:p-4"
  >
    <div class="flex w-full max-w-3xl flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4 shadow-2xl sm:flex-row sm:items-center sm:gap-5 sm:p-5">
      <p class="flex-1 text-[13px] leading-relaxed text-slate-600 sm:text-sm">{{ t('cookie_text') }}</p>
      <div class="flex shrink-0 gap-2">
        <button
          type="button"
          data-testid="cookie-decline"
          class="flex-1 rounded-full border border-slate-300 px-5 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50 sm:flex-none"
          @click="declineConsent"
        >
          {{ t('cookie_decline') }}
        </button>
        <button
          type="button"
          data-testid="cookie-accept"
          class="flex-1 rounded-full bg-slate-900 px-5 py-2 text-sm font-bold text-white hover:bg-slate-700 sm:flex-none"
          @click="acceptConsent"
        >
          {{ t('cookie_accept') }}
        </button>
      </div>
    </div>
  </div>
</template>
