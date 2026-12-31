import assert from 'node:assert/strict'
import test from 'node:test'
import {slots} from './schedule.mjs'
const state={}
const store={
  get:async k=>({[k]:structuredClone(state[k])}),
  set:async obj=>Object.assign(state,structuredClone(obj))
}
const messages=[]
let alarm,install,registered=false,calls=0,tab
const event=fn=>({addListener:fn})
const files=[{type:'image/png',size:3,name:'image.png',data:'data:image/png;base64,YWJj'}]
globalThis.chrome={
 storage:{local:store,session:store},
 runtime:{onMessage:event(cb=>messages.push(cb)),getURL:p=>'chrome-extension://fake/'+p,
 onStartup:event(cb=>install=cb),onInstalled:event(()=>{})},
 alarms:{get:async()=>null,create:async()=>{registered=true},clear:async()=>{},onAlarm:event(cb=>alarm=cb)},
 tabs:{create:async({url})=>tab={id:2,url,status:'complete',active:true},get:async()=>tab},
 scripting:{executeScript:async({args})=>{
   calls++
   assert.equal(state.plan.jobs[0].status,'running')
   assert.deepEqual(args[3],files)
   const check=()=>new Promise(resolve=>messages[1]({type:'check-plan',link:tab.url,ticket:args[4]},{tab,frameId:0},resolve))
   assert.ok(await check())
   assert.equal(await check(),false)
   return [{result:'Đã bấm đăng một lần.'}]
 }}
}
await import('./worker.js')
test('alarm restoration, simultaneous wakeup, one-shot authorization and no replay', async()=>{
 const now=Date.now()
 state.plan={id:'demo',identity:'Shop',text:'Test',state:'active',minutes:2,lastStart:0,
 jobs:slots([{url:'https://www.facebook.com/groups/demo/'}],now-10,2,now-20)}
 state.approvedFiles={id:'demo',files}
 await install()
 assert.ok(registered)
 const tick=()=>alarm({name:'pp-schedule'})
 await Promise.all([tick(),tick()])
 await tick()
 assert.equal(state.plan.jobs[0].status,'submitted')
 assert.equal(state.plan.state,'done')
 assert.equal(calls,1)
})
