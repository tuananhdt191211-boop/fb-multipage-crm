"""Real isolated browser documents with stub Chrome transport and no external network."""
import os
from pathlib import Path
from zipfile import ZipFile
import asyncio
from playwright.async_api import async_playwright

bundle = ZipFile(Path(__file__).resolve().parents[1]/'web-vue/public/PagePilot-Facebook.zip')
urls = [
    'https://www.facebook.com/messages/e2ee/t/123/',
    'https://business.facebook.com/latest/inbox/all?asset_id=15&selected_item_id=24',
    'https://www.messenger.com/t/123',
    'https://www.messenger.com/t/456',
    'https://www.messenger.com/t/789',
    'https://www.facebook.com/messages/t/999',
    'https://www.facebook.com/messages/t/333',
]
base='https://local.test/'
async def serve(route):
    url=route.request.url
    if url.startswith(base):
        return await route.fulfill(body=bundle.read(url[len(base):]),content_type='text/html' if url.endswith('html') else 'text/javascript' if url.endswith('js') else 'text/css')
    if url not in urls:
        return await route.abort()
    index=urls.index(url)
    name=['Lan','Đức','Lan','Draft','Blocked','Changed','Locked'][index]
    editor='<textarea aria-label="Message"></textarea>' if index==1 else '<div role="textbox" contenteditable="true"></div>'
    return await route.fulfill(content_type='text/html',body=f'''<meta charset="utf-8">
    <main><header><h2>{name}</h2></header><div role="log">3 ngày trước</div>
    <div>{editor}<button aria-label="Gửi" onclick="window.clicks++;const b=document.querySelector('textarea,[role=textbox]');window.sent=b.value??b.innerText;b.value='';b.innerText=''">Send</button></div>
    </main><script>window.clicks=0</script>''')

async def main(pw):
    browser=await pw.chromium.launch(executable_path=os.getenv('CHROME_BIN'),args=['--no-sandbox','--no-zygote','--single-process','--disable-gpu'])
    context=await browser.new_context()
    await context.route('**/*',serve)
    tabs=[]
    for url in urls:
        tab=await context.new_page()
        await tab.goto(url)
        tabs.append(tab)
    await tabs[3].locator('[role=textbox]').fill('Dữ liệu cũ')
    await tabs[4].evaluate("document.body.insertAdjacentHTML('beforeend','<div role=alert>You cannot send messages</div>')")
    await tabs[6].evaluate("document.querySelector('button').disabled=true")
    panel=await context.new_page()
    panel.set_default_timeout(8000)
    async def execute(target,source,args):
        ident=target['tabId']
        doc='doc'+str(ident)
        if len(args)>1 and args[1]!='start':
            assert target['documentIds']==[doc]
        return [dict(documentId=doc,result=await tabs[ident].evaluate('args=>('+source+')(...args)',args))]
    await panel.expose_function('runInTab',execute)
    await panel.add_init_script('''const store={}
      Object.assign(window.chrome ||= {},{
        permissions:{request:async()=>true},
        tabs:{query:async()=>window.tabs},
        storage:{local:{get:async k=>({[k]:store[k]}),set:async o=>Object.assign(store,o),remove:async k=>delete store[k]}},
        scripting:{executeScript:({target,func,args})=>runInTab(target,func.toString(),args)}
      })''')
    await panel.goto(base+'local.html')
    await panel.evaluate('urls=>window.tabs=urls.map((url,id)=>({id,url,status:"complete"}))',urls)
    async def scan():
        await panel.click('#read')
        await panel.wait_for_selector('#read:enabled')
        assert await panel.inner_text('#total')=='6',await panel.inner_text('body')
    async def approve():
        assert await panel.is_disabled('#run')
        await panel.check('#consent')
        await panel.click('#run')
        await panel.wait_for_selector('#read:enabled')
    await scan()
    checks=panel.locator('#rows input')
    assert await checks.nth(2).is_disabled() and await checks.nth(3).is_disabled()
    await checks.nth(0).check()
    await checks.nth(1).check()
    await panel.fill('#text','Chào {{full_name}}')
    assert 'Chào Đức' in await panel.inner_text('#preview')
    await approve()
    assert await panel.inner_text('#clicked')=='2',await panel.inner_text('body')
    assert await tabs[0].evaluate('sent')=='Chào Lan'
    assert await tabs[1].evaluate('sent')=='Chào Đức'
    await scan()
    assert await checks.nth(0).is_disabled() and await checks.nth(1).is_disabled()
    await checks.nth(4).check()
    await checks.nth(5).check()
    await tabs[5].evaluate("document.querySelector('h2').textContent='Someone else'")
    await approve()
    assert await checks.nth(5).is_checked() and 'Người nhận đã đổi' in await panel.inner_text('#rows')
    await approve()
    assert 'Không có nút' in await panel.inner_text('#rows')
    assert [await t.evaluate('clicks') for t in tabs]==[1,1,0,0,0,0,0]
    assert await tabs[3].inner_text('[role=textbox]')=='Dữ liệu cũ'
    # Restart with only two inbox tabs. Simulate list virtualization and
    # create background documents only when the approved queue asks for them.
    await panel.reload()
    sources=['https://www.facebook.com/messages/', 'https://business.facebook.com/latest/inbox/all?asset_id=15']
    await context.route('**/messages/',lambda r:r.fulfill(body='<html></html>',content_type='text/html'))
    await context.route('**/latest/inbox/all?asset_id=15',lambda r:r.fulfill(body='<html></html>',content_type='text/html'))
    initial=[]
    for idx,url in enumerate(sources):
        tab=await context.new_page()
        await tab.goto(url)
        initial.append(dict(id=len(tabs),url=url,status='complete'))
        tabs.append(tab)
        await tab.evaluate("""([url,name,virtual])=>{
          document.body.innerHTML='<nav style="height:80px;overflow:auto"><div style="height:220px"><a><strong></strong><time datetime="2020-01-01T00:00:00Z">old</time></a></div></nav>'
          const a=document.querySelector('a'), nav=document.querySelector('nav')
          a.href=url
          a.firstChild.textContent=name
          if(virtual) nav.onscroll=()=>{
            if(nav.scrollTop>40) {
              a.href='/messages/t/1000'
              a.firstChild.textContent='Recent'
              a.lastChild.dateTime=new Date().toISOString()
              if(!document.querySelector('#more')) nav.insertAdjacentHTML('beforeend','<a id="more" href="/messages/t/1001"><strong>Unknown</strong></a>')
            }
          }
        }""",[urls[idx],['Lan','Đức'][idx],idx==0])
    await panel.evaluate("""([initial,known])=>{
      window.tabs=initial
      window.created=[]
      window.closedTabs=[]
      chrome.tabs.create=async opts=>{
        const id=known.indexOf(opts.url)
        if(opts.active!==false || id<0) throw Error()
        created.push(id)
        return {id}
      }
      chrome.tabs.get=async id=>({url:known[id],status:'complete',active:false})
      chrome.tabs.remove=async id=>closedTabs.push(id)
    }""",[initial,urls])
    for tab in tabs[:2]:
        await tab.reload()
        await tab.evaluate("""()=>{window.clicks=0;document.querySelector('[role=log]').innerHTML='<div role="row"><time datetime="2020-01-01T00:00:00Z">old</time></div>'}""")
    await panel.click('#scan')
    await panel.click('#stop')
    await panel.wait_for_selector('#scan:enabled')
    assert await panel.inner_text('#total')=='0'
    await panel.click('#scan')
    await panel.wait_for_selector('#scan:enabled',timeout=30000)
    assert await panel.inner_text('#total')=='4',await panel.inner_text('body')
    await panel.click('#pick')
    assert await panel.inner_text('#count')=='2'
    await panel.fill('#text','Xin chào {{full_name}}')
    assert await panel.evaluate('created')==[]
    await approve()
    assert await panel.evaluate('created')==[0,1],await panel.inner_text('body')
    assert await panel.evaluate('closedTabs')==[0,1],await panel.inner_text('body')
    assert [await t.evaluate('clicks') for t in tabs[:2]]==[1,1]
    await tabs[0].evaluate("document.querySelector('time').dateTime=new Date().toISOString()")
    result=await panel.evaluate("""async url=>{
      const {thread}=await import('./thread.mjs')
      return (await chrome.scripting.executeScript({target:{tabId:0,documentIds:['doc0']},func:thread,args:[url,'Lan','Blocked',true]}))[0].result
    }""",urls[0])
    assert '24 giờ' in result['reason']
    assert await tabs[0].evaluate('clicks')==1
    print('History ZIP OK: cancel, virtual scroll, recent/unknown, both inboxes, auto open/close, stale activity')
    await browser.close()
    print('Standalone ZIP OK: consent, personal, Page, duplicate, warning, draft, changed recipient, queue stop, locked control.')

async def run():
    async with async_playwright() as pw:
        await main(pw)

if __name__=="__main__":
    asyncio.run(run())
