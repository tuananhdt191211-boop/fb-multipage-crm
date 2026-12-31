import test from 'node:test'
import assert from 'node:assert/strict'
import {destination,windowHint} from './links.mjs'

test('Allow only the matching Facebook or Messenger destination', () => {
  for (const [type,url] of [
    ['personal','https://www.messenger.com/e2ee/t/123'],
    ['personal','https://www.facebook.com/messages/t/123/'],
    ['group','https://www.facebook.com/groups/shop.vn/'],
    ['page','https://business.facebook.com/latest/inbox/all?asset_id=15&selected_item_id=24']
  ]) {
    assert.equal(destination(type,url),url)
    for (const other of ['personal','group','page']) if (type!==other) assert.equal(destination(other,url),'')
  }
  assert.equal(destination('group','https://m.facebook.com/groups/42?ref=abc'),'https://www.facebook.com/groups/42/')
})
test('Reject non-HTTPS, credentials, redirects and incomplete destinations', () => {
  for (const url of ['javascript:alert(1)','https://facebook.com.evil.org/groups/123',
    'https://example.com@facebook.com/groups/123','http://facebook.com/groups/123',
    'https://facebook.com/groups/123/posts/456','https://facebook.com:999/groups/123',
    'https://business.facebook.com/latest/inbox/all?asset_id=1','https://www.messenger.com/l.php?u=test'])
    for(const kind of ['personal','group','page']) assert.equal(destination(kind,url),'')
})
test('24h and 7d hints never grant permission', () => {
  const start = '2026-01-01T00:00:00Z'
  const at = hours => windowHint(start,Date.parse(start)+hours*3600000)
  assert.match(at(23.99),/trong vòng/)
  assert.match(at(24),/Đã qua/)
  assert.match(at(168),/Từ 7/)
  assert.match(at(-1),/Chưa rõ/)
  assert.match(windowHint(''),/Chưa rõ/)
})
