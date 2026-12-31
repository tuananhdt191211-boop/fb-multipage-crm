<script setup lang="ts">
import {computed,onMounted,ref,watch} from 'vue'
import {api} from '../lib/api'
const props=defineProps<{id:number;video:string;caption:string}>()
const emit=defineEmits<{close:[];sent:[]}>()
type Creator={creator_nickname:string;privacy_level_options:string[];comment_disabled:boolean;duet_disabled:boolean;stitch_disabled:boolean}
const creator=ref<Creator>(),ai=ref(false),busy=ref(false),error=ref(''),ready=ref(false)
const caption=ref(props.caption),privacy=ref(''),comment=ref(false),duet=ref(false),stitch=ref(false)
const disclose=ref(false),own=ref(false),paid=ref(false),consent=ref(false)
const labels:Record<string,string>={SELF_ONLY:'Chỉ mình tôi',PUBLIC_TO_EVERYONE:'Công khai',MUTUAL_FOLLOW_FRIENDS:'Bạn bè',FOLLOWER_OF_CREATOR:'Người theo dõi'}
const paidAllowed=(value:string)=>['PUBLIC_TO_EVERYONE','MUTUAL_FOLLOW_FRIENDS'].includes(value)
const valid=computed(()=>ready.value&&creator.value?.privacy_level_options.includes(privacy.value)&&disclose.value&&(own.value||paid.value)&&(!paid.value||paidAllowed(privacy.value))&&caption.value.length<=2200&&consent.value&&!busy.value)
watch([caption,privacy,comment,duet,stitch,own,paid,disclose],()=>{consent.value=false})
watch(disclose,v=>{if(!v){own.value=false;paid.value=false}})
const path='/agents/social-video/deliveries/'+props.id
onMounted(async()=>{
 try{const {data}=await api.post(path+'/creator');creator.value=data.creator;ai.value=data.ai}
 catch(e:any){error.value=e.response?.data?.code==='duration_invalid'?'Video vượt giới hạn thời lượng hoặc không đọc được file.':'Không thể xác minh tài khoản và video. Kiểm tra quyền đăng trực tiếp, sản phẩm và kế hoạch.'}
})
async function publish(){
 if(!valid.value)return
 busy.value=true;error.value=''
 try{
  await api.post(path+'/publish',{caption:caption.value,privacy:privacy.value,comment:comment.value,duet:duet.value,stitch:stitch.value,own:own.value,paid:paid.value,consent:consent.value})
  emit('sent')
 }catch(e:any){
  error.value=e.response?.data?.code==='creator_consent'?'Cài đặt tài khoản đã thay đổi. Đóng và mở lại để kiểm tra.':'Chưa xác nhận được kết quả. Kiểm tra lịch sử và TikTok trước khi đăng lại.'
  creator.value=undefined
 }finally{busy.value=false}
}
</script>
<template>
 <section class="mt-4 rounded-xl border border-slate-200 bg-slate-50 p-4">
  <div class="flex justify-between gap-3"><h4 class="font-bold">Duyệt video TikTok</h4><button :disabled="busy" class="text-sm underline" @click="emit('close')">Đóng</button></div>
  <p v-if="error" role="alert" class="mt-2 text-sm text-amber-800">{{ error }}</p>
  <p v-else-if="!creator" class="mt-2 text-sm">Đang kiểm tra tài khoản và thời lượng…</p>
  <div v-if="creator" class="mt-3 grid gap-4 md:grid-cols-[210px_1fr]">
   <div><video :src="video" controls playsinline preload="metadata" class="mx-auto max-h-96 w-full rounded-xl bg-black" @loadedmetadata="ready=true" @error="ready=false"/><p v-if="ai" class="mt-2 text-xs">Video sẽ được gắn nhãn do AI tạo.</p></div>
   <fieldset :disabled="busy" class="min-w-0 space-y-3 text-sm">
    <p class="font-semibold" data-i18n="skip">TikTok · {{ creator.creator_nickname }}</p>
    <label class="block">Caption TikTok<textarea v-model="caption" maxlength="2200" rows="4" class="mt-1 w-full rounded-lg border border-slate-300 bg-white p-2"/></label>
    <label class="block">Ai có thể xem video?<select v-model="privacy" class="mt-1 w-full rounded-lg border border-slate-300 bg-white p-2"><option value="" disabled>Chọn quyền riêng tư</option><option v-for="p in creator.privacy_level_options" :key="p" :value="p" :disabled="paid&&!paidAllowed(p)">{{ labels[p]||p }}</option></select></label>
    <div class="flex flex-wrap gap-4">
     <label :class="{'opacity-50':creator.comment_disabled}"><input v-model="comment" type="checkbox" :disabled="creator.comment_disabled"/> Bình luận</label>
     <label :class="{'opacity-50':creator.duet_disabled}"><input v-model="duet" type="checkbox" :disabled="creator.duet_disabled"/> Duet</label>
     <label :class="{'opacity-50':creator.stitch_disabled}"><input v-model="stitch" type="checkbox" :disabled="creator.stitch_disabled"/> Stitch</label>
    </div>
    <label class="block"><input v-model="disclose" type="checkbox"/> Khai báo nội dung thương mại</label>
    <p class="text-xs text-slate-600">Video giới thiệu sản phẩm cần chọn thương hiệu của bạn hoặc đối tác trả phí.</p>
    <div v-if="disclose" class="space-y-2">
     <label class="block"><input v-model="own" type="checkbox"/> Thương hiệu của tôi</label>
     <label class="block"><input v-model="paid" type="checkbox"/> Hợp tác trả phí</label>
     <p v-if="paid" class="text-xs">Video sẽ có nhãn hợp tác trả phí. Chỉ chọn công khai hoặc bạn bè.</p>
     <p v-else-if="own" class="text-xs">Video sẽ có nhãn nội dung quảng bá.</p>
    </div>
    <div><label><input v-model="consent" type="checkbox"/> Tôi đã xem video và đồng ý với</label> <a class="underline" href="https://www.tiktok.com/legal/page/global/music-usage-confirmation/en" target="_blank" rel="noopener noreferrer">Music Usage Confirmation</a><span v-if="paid"> &amp; <a class="underline" href="https://www.tiktok.com/legal/page/global/bc-policy/en" target="_blank" rel="noopener noreferrer">Branded Content Policy</a></span> của TikTok.</div>
    <button class="rounded-xl bg-slate-900 px-4 py-2 font-bold text-white disabled:opacity-40" :disabled="!valid" @click="publish">Đăng video lên TikTok</button>
    <p class="text-xs text-slate-600">TikTok có thể mất vài phút để xử lý và hiển thị video.</p>
   </fieldset>
  </div>
 </section>
</template>
