import test from 'node:test'
import assert from 'node:assert/strict'
import {sendTest,summary,observe} from './diagnostic.mjs'
const row={channel:'page',name:'Private',url:'https://business.facebook.com/',key:'private',age:'old'}
test('report excludes contact details and marks incomplete or unavailable lists',()=>{
  const logs=[{channel:'page',state:'stalled',steps:4,rejectedObservations:1}]
  const page=summary([row,{...row,age:'unknown'},{...row,age:'recent'}],logs,'page')
  assert.equal(page.scope,'partial')
  assert.deepEqual([page.total,page.unknown,page.recent,page.over24],[3,1,1,1])
  assert.equal(summary([row],logs,'personal').scope,'no_inbox')
  assert.doesNotMatch(JSON.stringify(page),/private|https/i)
})
test('no sends for unknown, recent, prior attempt or duplicate across modes',async()=>{
  const t=summary([],[],'page').test
  for(const age of ['unknown','recent']) await sendTest({...row,age},t,()=>false)
  assert.equal(t.stage,'idle')
  Object.defineProperty(navigator,'locks',{value:{request:async(_k,_o,fn)=>fn(true)},configurable:true})
  globalThis.chrome={storage:{local:{get:async key=>({[key]:Date.now()})}}}
  await sendTest(row,t,()=>false)
  assert.equal(t.stage,'duplicate')
  assert.equal(t.clicked,false)
  delete globalThis.chrome
  delete navigator.locks
  await sendTest(row,t,()=>false)
  assert.equal(t.stage,'duplicate')
})
test('a missing tab or unrelated signal cannot establish delivery',async()=>{
  const t={clicked:true,receipt:'none'}
  globalThis.chrome={scripting:{executeScript:async()=>[{result:'unrecognized'}]}}
  await observe(row,t)
  assert.equal(t.receipt,'unavailable')
  globalThis.chrome.scripting.executeScript=async()=>[{result:'failed'}]
  await observe(row,t)
  assert.equal(t.receipt,'failed')
  delete globalThis.chrome
})
