<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { AlertCircle, Lock, Mail } from 'lucide-vue-next'
import { useAuthStore } from '../stores/auth.stores'
import AuthLayout from '../components/AuthLayout.vue'
import SocialAuthButtons from '../components/SocialAuthButtons.vue'

const router = useRouter()
const route = useRoute()
const auth = useAuthStore()

const email = ref('')
const password = ref('')

async function handleLogin() {
  if (!email.value.trim() || !password.value) return
  const ok = await auth.login({
    email: email.value.trim(),
    password: password.value
  })
  if (ok) {
    const redirect =
      typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/')
        ? route.query.redirect
        : '/'
    router.replace(redirect)
  }
}

</script>

<template>
  <AuthLayout title="Đăng nhập PagePilot CRM" subtitle="Quản lý hộp thư gộp đa Fanpage & trợ lý AI tư vấn khách hàng">
    <div v-if="auth.error" role="alert" class="flex items-start gap-2 rounded-lg border border-red-200 bg-red-50 px-3.5 py-2.5 text-sm text-red-700">
      <AlertCircle class="mt-0.5 h-4 w-4 shrink-0" />
      <span>{{ auth.error }}</span>
    </div>

    <form class="space-y-4" @submit.prevent="handleLogin">
      <div>
        <label for="login_email" class="mb-1.5 block text-sm font-medium text-slate-700">Email</label>
        <div class="relative">
          <Mail class="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input id="login_email" v-model="email" type="email" required autocomplete="email" placeholder="admin@pagepilot.vn" class="w-full rounded-lg border border-slate-300 bg-white py-2.5 pl-10 pr-3.5 text-sm text-slate-900 outline-none transition-colors focus:border-emerald-600 focus:ring-2 focus:ring-emerald-100" />
        </div>
      </div>

      <div>
        <label for="login_password" class="mb-1.5 block text-sm font-medium text-slate-700">Mật khẩu</label>
        <div class="relative">
          <Lock class="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input id="login_password" v-model="password" type="password" required autocomplete="current-password" class="w-full rounded-lg border border-slate-300 bg-white py-2.5 pl-10 pr-3.5 text-sm text-slate-900 outline-none transition-colors focus:border-emerald-600 focus:ring-2 focus:ring-emerald-100" />
        </div>
      </div>

      <button type="submit" :disabled="auth.loading" class="flex h-11 w-full items-center justify-center rounded-lg bg-emerald-600 px-4 text-sm font-semibold text-white transition-colors hover:bg-emerald-700 disabled:opacity-60">
        {{ auth.loading ? 'Đang đăng nhập...' : 'Đăng nhập hệ thống' }}
      </button>
    </form>

    <div class="flex items-center gap-3 text-xs text-slate-500">
      <span class="h-px flex-1 bg-slate-200" /><span>Hoặc tiếp tục với</span><span class="h-px flex-1 bg-slate-200" />
    </div>
    <SocialAuthButtons />

    <p class="text-sm text-slate-600">
      Chưa có tài khoản?
      <router-link to="/register" class="font-semibold text-emerald-700 hover:underline">Đăng ký ngay</router-link>
    </p>
  </AuthLayout>
</template>
