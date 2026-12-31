import test from 'node:test'
import assert from 'node:assert/strict'
import {slots,nextSlot,grace} from './schedule.mjs'
const groups=['one','two'].map(name=>({name,url:'https://www.facebook.com/groups/'+name+'/'}))
const start=1900000000000
const build=()=>({state:'active',lastStart:0,minutes:2,jobs:slots(groups,start,2,start-1)})
test('only future, unique, valid groups and sane intervals',()=>{
 for(const args of [[[],start,2],[groups,start-2,2],[groups,start,1],[groups,start,NaN],[[groups[0],groups[0]],start,2],[[{url:'https://example.org/'}],start,3]])
   assert.throws(()=>slots(...args,start-1))
})
test('first alarm claims once, interrupted jobs are never replayed',()=>{
 const p=build()
 assert.equal(nextSlot(p,start-1),null)
 assert.equal(nextSlot(p,start).name,'one')
 assert.equal(nextSlot(p,start+1000),null)
 assert.equal(p.jobs[0].status,'unknown')
 assert.equal(nextSlot(p,start+120000).name,'two')
 p.jobs[1].status='submitted'
 assert.equal(nextSlot(p,start+130000),null)
 assert.equal(p.state,'done')
})
test('missed slots skip and a pause never fires',()=>{
 const p=build()
 p.state='paused'
 assert.equal(nextSlot(p,start),null)
 p.state='active'
 assert.equal(nextSlot(p,start+grace+1).name,'two')
 assert.equal(p.jobs[0].status,'missed')
})
test('no burst when multiple jobs are late',()=>{
 const p=build()
 nextSlot(p,start+300000).status='submitted'
 assert.equal(nextSlot(p,start+300001),null)
})
