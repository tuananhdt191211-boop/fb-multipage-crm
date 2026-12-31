import assert from 'node:assert/strict'
import test from 'node:test'
let handler, calls=0
const storage={}
const popup='chrome-extension://demo/popup.html'
const link='https://www.facebook.com/groups/demo/'
globalThis.chrome={
  alarms:{onAlarm:{addListener(){}}},
  runtime:{onInstalled:{addListener(){}},onStartup:{addListener(){}},getURL:()=>popup,onMessage:{addListener:fn=>{handler??=fn}}},
  storage:{session:{get:async k=>({[k]:storage[k]}),set:async obj=>Object.assign(storage,obj)}},
  tabs:{create:async()=>({id:4}),get:async()=>({status:'complete',active:true,url:link})},
  scripting:{executeScript:async({args,target})=>{
    assert.deepEqual(args,[link,'Shop','hello'])
    assert.equal(target.tabId,4)
    calls++
    return [{result:'clicked'}]
  }}
}
await import('./worker.js')
test('only the popup can submit, and duplicate requests do not issue extra clicks', async()=>{
 const job={type:'publish-group',text:'hello',identity:'Shop',link}
 assert.equal(handler(job,{url:link},()=>assert.fail()),undefined)
 const submit=()=>new Promise(done=>handler(job,{url:popup},done))
 const first=submit()
 assert.match((await submit()).message,/Đang bận/)
 assert.equal((await first).message,'clicked')
 await new Promise(resolve=>setImmediate(resolve))
 assert.match((await submit()).message,/5 phút/)
 assert.equal(calls,1)
})
