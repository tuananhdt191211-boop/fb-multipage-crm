import test from 'node:test'
import assert from 'node:assert/strict'
import {activity,candidate,mailbox} from './history.mjs'
const now=Date.parse('2026-12-31T12:00:00Z')
test('age is strictly older than one day, never guessed from a date without timezone',()=>{
  for(const label of ['3 ngày trước','25 hours ago','2w','2026-12-30T11:59:59Z',String((now-86401000)/1000)])
    assert.equal(activity([label],now),'old')
  for(const label of ['1d','24 giờ','2026-12-30T12:00:00Z','3 minutes ago','hôm qua'])
    assert.equal(activity(['2 weeks ago',label],now),'recent')
  for(const label of ['1m','y','2026-11-01','2027-01-01T00:01:00Z',''])
    assert.equal(activity([label],now),'unknown')
})
test('thread links cannot change origin, Page or platform',()=>{
  const source='https://business.facebook.com/latest/inbox/all?asset_id=77'
  const good=source+'&selected_item_id=1'
  const entry=url=>candidate({url,name:'Lan',stamps:['3 ngày trước']},source,now)
  assert.equal(entry(good).url,good)
  for(const bad of [good+'&asset_id=77',good.replace('77','88'),good+'&platform=INSTAGRAM',good+'&selected_item_id=9',
    'https://www.messenger.com/t/123','https://evil.test/t/123',source]) assert.equal(entry(bad),undefined)
  assert.equal(mailbox('https://www.facebook.com/messages/'),'personal')
  assert.equal(mailbox('https://www.facebook.com/groups/123'),undefined)
})
